package main

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

func main() {
	if len(os.Args) < 4 || len(os.Args)%2 != 0 {
		fmt.Fprintln(os.Stderr, "usage: coupling <module dir> (<package pattern> <concepts file>)...")
		os.Exit(2)
	}
	cycles, misplaced := 0, 0
	var found []string
	for of := range slices.Chunk(os.Args[2:], 2) {
		is, err := check(os.Args[1], of[0], of[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, "coupling:", err)
			os.Exit(2)
		}
		for _, p := range slices.Concat(is.misplaced, is.cycles) {
			fmt.Println(p)
		}
		cycles, misplaced = cycles+len(is.cycles), misplaced+len(is.misplaced)
		says := fmt.Sprintf("%s has %s between concepts", of[0], counted(len(is.cycles), "cycle"))
		if len(is.misplaced) > 0 {
			says += fmt.Sprintf(" and %s without exactly one concept", counted(len(is.misplaced), "file"))
		}
		found = append(found, says)
	}
	if cycles > 0 {
		fmt.Println("\n" + cycleAdvice)
	}
	if misplaced > 0 {
		fmt.Println("\n" + fileAdvice)
	}
	fmt.Println("\ncoupling: " + strings.Join(found, "; "))
}

func counted(n int, what string) string {
	switch n {
	case 0:
		return "no " + what + "s"
	case 1:
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

type problems struct{ misplaced, cycles []string }

const cycleAdvice = `A cycle between concepts means a boundary is in the wrong place. Don't move a function or add an
allow-list entry just to make this pass. Reflect first:
- Should one of these concepts be its own package, so the compiler guards the boundary? It should be if
  it's describable in one sentence without "and", needs little from its siblings, has a small surface,
  and can be tested alone.
- Should the two concepts be one?
- Is a shared piece of vocabulary hiding in one of them that belongs in a leaf package?
Fix the design, then update concepts.txt if the concepts changed.`

const fileAdvice = `Every file has one owner concept. If none fits, ask whether this is a new concept (and whether it
should be a package) before adding it to an existing one.`

type concepts struct {
	names []string
	globs map[string][]string
}

func readConcepts(path string) (concepts, error) {
	f, err := os.Open(path)
	if err != nil {
		return concepts{}, err
	}
	defer f.Close()
	c := concepts{globs: map[string][]string{}}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		name, files, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) == "" {
			return c, fmt.Errorf("%s:%d: write a concept as `name: file.go other_*.go`", path, n)
		}
		name = strings.TrimSpace(name)
		if _, dup := c.globs[name]; dup {
			return c, fmt.Errorf("%s:%d: %s is listed twice", path, n, name)
		}
		c.names = append(c.names, name)
		c.globs[name] = strings.Fields(files)
	}
	return c, sc.Err()
}

func (c concepts) of(file string) []string {
	var in []string
	for _, n := range c.names {
		if slices.ContainsFunc(c.globs[n], func(g string) bool { ok, _ := filepath.Match(g, file); return ok }) {
			in = append(in, n)
		}
	}
	return in
}

type link struct{ from, to string }

func check(dir, pattern, conceptsPath string) (is problems, err error) {
	c, err := readConcepts(conceptsPath)
	if err != nil {
		return is, err
	}
	pkgs, err := load(dir, pattern)
	if err != nil {
		return is, err
	}
	conceptOf := map[string]string{}
	pkgDir := filepath.Dir(pkgs[0].GoFiles[0])
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		return is, err
	}
	for _, e := range entries {
		f := e.Name()
		if e.IsDir() || !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") {
			continue
		}
		switch in := c.of(f); len(in) {
		case 0:
			is.misplaced = append(is.misplaced, "no concept: "+f)
		case 1:
			conceptOf[f] = in[0]
		default:
			is.misplaced = append(is.misplaced, fmt.Sprintf("in more than one concept: %s (%s)", f, strings.Join(in, ", ")))
		}
	}
	uses, seen := map[link]map[string]int{}, map[string]bool{}
	for _, p := range pkgs {
		for _, f := range p.Syntax {
			from := conceptOf[filepath.Base(p.Fset.Position(f.Pos()).Filename)]
			if from == "" {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				obj := p.TypesInfo.Uses[id]
				if obj == nil || obj.Pkg() != p.Types || !obj.Pos().IsValid() || !declared(p.Types, obj) {
					return true
				}
				to, at := conceptOf[filepath.Base(p.Fset.Position(obj.Pos()).Filename)], p.Fset.Position(id.Pos()).String()
				if to == "" || to == from || seen[at] {
					return true
				}
				seen[at] = true
				l := link{from, to}
				if uses[l] == nil {
					uses[l] = map[string]int{}
				}
				uses[l][obj.Name()]++
				return true
			})
		}
	}
	for _, cycle := range cycles(c.names, uses) {
		var b strings.Builder
		fmt.Fprintf(&b, "cycle: %s -> %s", strings.Join(cycle, " -> "), cycle[0])
		for i, from := range cycle {
			to := cycle[(i+1)%len(cycle)]
			fmt.Fprintf(&b, "\n  %s -> %s: %s", from, to, top(uses[link{from, to}]))
		}
		is.cycles = append(is.cycles, b.String())
	}
	return is, nil
}

var systems = []string{"darwin", "linux", "windows"}

func load(dir, pattern string) ([]*packages.Package, error) {
	pkgs := make([]*packages.Package, len(systems))
	errs := make([]error, len(systems))
	var wg sync.WaitGroup
	for i, goos := range systems {
		wg.Go(func() {
			cfg := &packages.Config{Dir: dir, Env: append(os.Environ(), "GOOS="+goos),
				Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo}
			loaded, err := packages.Load(cfg, pattern)
			switch {
			case err != nil:
				errs[i] = err
			case len(loaded) != 1:
				errs[i] = fmt.Errorf("%s: want one package, got %d", pattern, len(loaded))
			case len(loaded[0].Errors) > 0:
				errs[i] = fmt.Errorf("%s: %w", goos, loaded[0].Errors[0])
			default:
				pkgs[i] = loaded[0]
			}
		})
	}
	wg.Wait()
	return pkgs, errors.Join(errs...)
}

func declared(pkg *types.Package, obj types.Object) bool {
	switch o := obj.(type) {
	case *types.Label, *types.PkgName:
		return false
	case *types.Var:
		return o.IsField() || o.Parent() == pkg.Scope()
	case *types.Func:
		return true
	}
	return obj.Parent() == pkg.Scope()
}

func top(names map[string]int) string {
	keys := make([]string, 0, len(names))
	for k := range names {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int { return cmp.Or(names[b]-names[a], strings.Compare(a, b)) })
	out := make([]string, 0, min(len(keys), 8))
	for _, k := range keys[:min(len(keys), 8)] {
		out = append(out, fmt.Sprintf("%s (%d)", k, names[k]))
	}
	if len(keys) > 8 {
		out = append(out, fmt.Sprintf("and %d more", len(keys)-8))
	}
	return strings.Join(out, ", ")
}

func cycles(names []string, uses map[link]map[string]int) [][]string {
	next := map[string][]string{}
	for l := range uses {
		next[l.from] = append(next[l.from], l.to)
	}
	for _, n := range names {
		slices.Sort(next[n])
	}
	seen := map[string]bool{}
	var out [][]string
	for _, n := range names {
		for _, m := range next[n] {
			path := shortest(next, m, n)
			if path == nil {
				continue
			}
			cycle := rotate(append([]string{n}, path[:len(path)-1]...))
			if key := strings.Join(cycle, " "); !seen[key] {
				seen[key] = true
				out = append(out, cycle)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b []string) int { return len(a) - len(b) })
	return out
}

func shortest(next map[string][]string, from, to string) []string {
	prev := map[string]string{from: ""}
	queue := []string{from}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if n == to {
			var path []string
			for at := to; at != ""; at = prev[at] {
				path = append([]string{at}, path...)
			}
			return path
		}
		for _, m := range next[n] {
			if _, ok := prev[m]; !ok {
				prev[m] = n
				queue = append(queue, m)
			}
		}
	}
	return nil
}

func rotate(cycle []string) []string {
	i := slices.Index(cycle, slices.Min(cycle))
	return append(slices.Clone(cycle[i:]), cycle[:i]...)
}
