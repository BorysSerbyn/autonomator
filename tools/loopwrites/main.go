package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/tools/go/packages"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: loopwrites <module dir> <package pattern> <interim writers file>")
		os.Exit(2)
	}
	found, err := check(os.Args[1], os.Args[2], os.Args[3])
	if err != nil {
		fmt.Fprintln(os.Stderr, "loopwrites:", err)
		os.Exit(2)
	}
	for _, f := range found {
		fmt.Println(f)
	}
	if len(found) > 0 {
		fmt.Println("\n" + advice)
		os.Exit(1)
	}
	fmt.Println("loopwrites: nothing but the loop writes a node, and an action only through its submit")
}

const advice = `Only the loop writes (coding-standards, rule 7): an action builds a Mutation and submits it, and the
loop applies it. Write the change as a Mutation's apply, or as a changing func, and submit it. A writer
that can't move yet is named in the interim writers file, with the phase that moves it; take its line
out when it does. An action changes memory only through the submit it's handed, which holds it to its
kind's Flow: return or submit the Mutation instead of calling change, or the loop, around it.`

var systems = []string{"linux", "darwin", "windows"}

func check(dir, pattern, writersPath string) ([]string, error) {
	interim, err := readWriters(writersPath)
	if err != nil {
		return nil, err
	}
	pkgs, err := load(dir, pattern)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var found []string
	add := func(line string) {
		if !seen[line] {
			seen[line] = true
			found = append(found, line)
		}
	}
	for _, p := range pkgs {
		c := callsAndWrites(p)
		for _, w := range c.outsideTheLoop(interim) {
			add(w.String())
		}
		for _, w := range actionWrites(p) {
			add(w)
		}
		for _, name := range interim {
			if len(c.outsideTheLoop(slices.DeleteFunc(slices.Clone(interim), func(n string) bool { return n == name }))) == len(c.outsideTheLoop(interim)) {
				add(fmt.Sprintf("%s: %s excuses no write now: take it out", writersPath, name))
			}
		}
	}
	slices.Sort(found)
	return found, nil
}

func readWriters(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for n, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		name, why, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(why) == "" {
			return nil, fmt.Errorf("%s:%d: write a writer as `function or file: why it isn't the loop's`", path, n+1)
		}
		names = append(names, strings.TrimSpace(name))
	}
	return names, nil
}

type write struct {
	at    token.Position
	in    string
	field string
}

func (w write) String() string {
	return fmt.Sprintf("%s:%d: %s writes %s outside the loop", w.at.Filename, w.at.Line, w.in, w.field)
}

type function struct {
	name    string
	file    string
	recv    types.Type
	applies bool
	callers []*function
	escapes bool
	writes  []write
}

type calls struct {
	p      *packages.Package
	owner  map[*types.Var]string
	change *types.Interface
	funcs  map[*types.Func]*function
	making map[types.Object]bool
}

func callsAndWrites(p *packages.Package) *calls {
	c := &calls{p: p, owner: nodeFields(p.Types), funcs: map[*types.Func]*function{}, making: map[types.Object]bool{}}
	if m := p.Types.Scope().Lookup("Mutation"); m != nil {
		c.change, _ = m.Type().Underlying().(*types.Interface)
	}
	var decls []*ast.FuncDecl
	for _, f := range p.Syntax {
		if strings.HasSuffix(p.Fset.Position(f.Pos()).Filename, "_test.go") {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				decls = append(decls, fn)
				f := p.TypesInfo.Defs[fn.Name].(*types.Func)
				c.funcs[f] = &function{name: funcName(fn), file: filepath.Base(p.Fset.Position(fn.Pos()).Filename), recv: recvType(f), applies: c.applies(fn)}
			}
		}
	}
	for _, fn := range decls {
		c.inspect(c.funcs[p.TypesInfo.Defs[fn.Name].(*types.Func)], fn.Body)
	}
	return c
}

func (c *calls) outsideTheLoop(interim []string) []write {
	inLoop := map[*function]bool{}
	for _, f := range c.funcs {
		inLoop[f] = f.applies || excused(f, interim) || len(f.callers) > 0 && !f.escapes
	}
	for changed := true; changed; {
		changed = false
		for _, f := range c.funcs {
			if inLoop[f] && !f.applies && !excused(f, interim) && slices.ContainsFunc(f.callers, func(by *function) bool { return !by.applies && !inLoop[by] }) {
				inLoop[f], changed = false, true
			}
		}
	}
	var out []write
	for _, f := range c.funcs {
		if !inLoop[f] {
			out = append(out, f.writes...)
		}
	}
	return out
}

func recvType(f *types.Func) types.Type {
	if r := f.Type().(*types.Signature).Recv(); r != nil {
		return r.Type()
	}
	return nil
}

func (c *calls) dispatched(f *types.Func) []*function {
	if callee := c.funcs[f.Origin()]; callee != nil {
		return []*function{callee}
	}
	i, ok := types.Unalias(recvTypeOr(f)).Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var to []*function
	for g, callee := range c.funcs {
		if g.Name() == f.Name() && callee.recv != nil && (types.Implements(callee.recv, i) || types.Implements(types.NewPointer(callee.recv), i)) {
			to = append(to, callee)
		}
	}
	return to
}

func recvTypeOr(f *types.Func) types.Type {
	if t := recvType(f); t != nil {
		return t
	}
	return types.Typ[types.Invalid]
}

func excused(f *function, interim []string) bool {
	return slices.ContainsFunc(interim, func(pattern string) bool {
		name, _ := path.Match(pattern, f.name)
		file, _ := path.Match(pattern, f.file)
		return name || file
	})
}

func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	t := fn.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	switch x := t.(type) {
	case *ast.IndexExpr:
		t = x.X
	case *ast.IndexListExpr:
		t = x.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

func (c *calls) isChange(t types.Type) bool {
	return c.change != nil && t != nil && (types.Implements(t, c.change) || types.Implements(types.NewPointer(t), c.change))
}

func (c *calls) applies(fn *ast.FuncDecl) bool {
	if fn.Recv == nil || fn.Name.Name != "apply" || len(fn.Recv.List) == 0 {
		return false
	}
	return c.isChange(c.p.TypesInfo.TypeOf(fn.Recv.List[0].Type))
}

func (c *calls) inspect(in *function, body ast.Node) {
	called := map[*ast.Ident]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				id, ok := lhs.(*ast.Ident)
				switch {
				case !ok:
					c.fieldWrite(in, lhs)
				case len(n.Lhs) == len(n.Rhs) && made(n.Rhs[i]):
					c.making[c.p.TypesInfo.ObjectOf(id)] = true
				}
			}
		case *ast.CallExpr:
			if tv, ok := c.p.TypesInfo.Types[n.Fun]; ok && tv.IsType() && c.isChange(tv.Type) {
				for _, arg := range n.Args {
					c.inspect(&function{name: in.name, applies: true}, arg)
				}
				return false
			}
			if id := calledIdent(n.Fun); id != nil {
				called[id] = !c.onMade(n.Fun)
			}
			c.atomicWrite(in, n)
		case *ast.Ident:
			if f, ok := c.p.TypesInfo.Uses[n].(*types.Func); ok {
				for _, callee := range c.dispatched(f) {
					onCall, isCall := called[n]
					switch {
					case onCall:
						callee.callers = append(callee.callers, in)
					case isCall:
					case !in.applies:
						callee.escapes = true
					}
				}
			}
		case *ast.IncDecStmt:
			c.fieldWrite(in, n.X)
		}
		return true
	})
}

func (c *calls) onMade(fun ast.Expr) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	base, ok := sel.X.(*ast.Ident)
	return ok && c.making[c.p.TypesInfo.Uses[base]]
}

func made(e ast.Expr) bool {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = u.X
	}
	switch x := e.(type) {
	case *ast.CompositeLit:
		return true
	case *ast.CallExpr:
		id := calledIdent(x.Fun)
		return id != nil && strings.HasPrefix(id.Name, "new")
	}
	return false
}

func calledIdent(fun ast.Expr) *ast.Ident {
	for {
		switch x := fun.(type) {
		case *ast.ParenExpr:
			fun = x.X
		case *ast.IndexExpr:
			fun = x.X
		case *ast.IndexListExpr:
			fun = x.X
		case *ast.SelectorExpr:
			return x.Sel
		case *ast.Ident:
			return x
		default:
			return nil
		}
	}
}

var atomicWrites = []string{"Store", "Swap", "CompareAndSwap", "Add", "And", "Or"}

func (c *calls) atomicWrite(in *function, call *ast.CallExpr) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !slices.Contains(atomicWrites, sel.Sel.Name) {
		return
	}
	fn, ok := c.p.TypesInfo.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != "sync/atomic" {
		return
	}
	c.fieldWrite(in, sel.X)
}

func (c *calls) fieldWrite(in *function, e ast.Expr) {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
			continue
		case *ast.StarExpr:
			e = x.X
			continue
		case *ast.IndexExpr:
			e = x.X
			continue
		case *ast.Ident:
			return
		case *ast.SelectorExpr:
			if base, ok := x.X.(*ast.Ident); ok && c.making[c.p.TypesInfo.Uses[base]] {
				return
			}
			if s, ok := c.p.TypesInfo.Selections[x]; ok && s.Kind() == types.FieldVal {
				if owner, ok := c.owner[s.Obj().(*types.Var)]; ok {
					in.writes = append(in.writes, write{at: c.p.Fset.Position(x.Sel.Pos()), in: in.name, field: owner + "." + x.Sel.Name})
					return
				}
			}
			e = x.X
			continue
		}
		return
	}
}

func nodeFields(pkg *types.Package) map[*types.Var]string {
	node := nodeInterface(pkg)
	if node == nil {
		return nil
	}
	held := map[*types.TypeName]bool{}
	var hold func(t types.Type)
	hold = func(t types.Type) {
		for {
			switch x := t.(type) {
			case *types.Pointer:
				if holdsNodes(x.Elem(), node) {
					return
				}
				t = x.Elem()
				continue
			case *types.Slice:
				t = x.Elem()
				continue
			case *types.Map:
				t = x.Elem()
				continue
			}
			break
		}
		named, ok := t.(*types.Named)
		if !ok || named.Obj().Pkg() != pkg || held[named.Obj()] {
			return
		}
		st, ok := named.Underlying().(*types.Struct)
		if !ok {
			return
		}
		held[named.Obj()] = true
		for f := range st.Fields() {
			hold(f.Type())
		}
	}
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		tn, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue
		}
		if t := tn.Type(); types.Implements(t, node) || types.Implements(types.NewPointer(t), node) {
			hold(t)
		}
	}
	owner := map[*types.Var]string{}
	for tn := range held {
		st := tn.Type().Underlying().(*types.Struct)
		for f := range st.Fields() {
			owner[f] = tn.Name()
		}
	}
	return owner
}

func holdsNodes(t types.Type, node *types.Interface) bool {
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for f := range st.Fields() {
		ft := f.Type()
		for {
			switch x := ft.(type) {
			case *types.Map:
				ft = x.Elem()
				continue
			case *types.Slice:
				ft = x.Elem()
				continue
			}
			break
		}
		if i, ok := ft.Underlying().(*types.Interface); ok && types.Identical(i, node) {
			return true
		}
	}
	return false
}

func nodeInterface(pkg *types.Package) *types.Interface {
	for _, imp := range pkg.Imports() {
		if strings.HasSuffix(imp.Path(), "/statustree") {
			if n := imp.Scope().Lookup("Node"); n != nil {
				i, _ := n.Type().Underlying().(*types.Interface)
				return i
			}
		}
	}
	return nil
}

func load(dir, pattern string) ([]*packages.Package, error) {
	pkgs := make([]*packages.Package, len(systems))
	errs := make([]error, len(systems))
	var wg sync.WaitGroup
	for i, goos := range systems {
		wg.Go(func() {
			cfg := &packages.Config{Dir: dir, Env: append(os.Environ(), "GOOS="+goos),
				Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports}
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
