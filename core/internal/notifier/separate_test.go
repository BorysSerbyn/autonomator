package notifier_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/BorysSerbyn/autonomator/core/"

var reachable = []string{"internal/notifier", "internal/atomicfile", "internal/filelock", "internal/product"}

func TestTheNotifierKnowsNothingOfTheApp(t *testing.T) {
	root := filepath.Join("..", "..")
	seen := map[string]bool{}
	var walk func(pkg string)
	walk = func(pkg string) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		if !slices.Contains(reachable, pkg) && pkg != "cmd/autono-notify" {
			t.Errorf("the notifier reaches %s", pkg)
			return
		}
		for _, imported := range coreImports(t, filepath.Join(root, filepath.FromSlash(pkg)), false) {
			walk(imported)
		}
	}
	walk("cmd/autono-notify")
}

func TestNothingInTheAppUsesTheNotifier(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if rel == "cmd/autono-notify" || rel == "internal/notifier" || strings.Contains(rel, "testdata") {
			return nil
		}
		if slices.Contains(coreImports(t, path, true), "internal/notifier") {
			t.Errorf("%s uses the notifier: it's a program of its own, reached through its protocol", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func coreImports(t *testing.T, dir string, withTests bool) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || !withTests && strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if pkg, ok := strings.CutPrefix(path, module); ok && !slices.Contains(out, pkg) {
				out = append(out, pkg)
			}
		}
	}
	return out
}
