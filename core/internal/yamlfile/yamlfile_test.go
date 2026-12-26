package yamlfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestConcurrentEditsAllLand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	_ = os.WriteFile(path, []byte("# keep me\nother: 1\n"), 0o600)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- EditSection(path, "settings", func(s *yaml.Node) error {
				Set(s, fmt.Sprintf("k%d", i), &yaml.Node{Kind: yaml.ScalarNode, Value: "v"})
				return nil
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(path)
	for i := range 20 {
		if !strings.Contains(string(b), fmt.Sprintf("k%d:", i)) {
			t.Fatalf("lost edit k%d:\n%s", i, b)
		}
	}
	if !strings.Contains(string(b), "# keep me") || !strings.Contains(string(b), "other: 1") {
		t.Fatalf("rest of the file not preserved:\n%s", b)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temp file left: %s", e.Name())
		}
	}
}

func TestDelete(t *testing.T) {
	m := &yaml.Node{Kind: yaml.MappingNode}
	Set(m, "a", &yaml.Node{Kind: yaml.ScalarNode, Value: "1"})
	if !Delete(m, "a") || Delete(m, "a") || Get(m, "a") != nil {
		t.Fatal("delete")
	}
}

func TestAnEditThatWouldBreakTheFileLeavesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	was := "remotes:\n  nas: &nas\n    destination: me@nas\n  pi: *nas\nsettings:\n  a: 1\n"
	_ = os.WriteFile(path, []byte(was), 0o600)
	takeOut := func(s *yaml.Node) error { Delete(s, "nas"); return nil }
	if err := EditSection(path, "remotes", takeOut); err == nil {
		t.Fatal("wrote an alias of what it took out")
	}
	if b, _ := os.ReadFile(path); string(b) != was {
		t.Fatalf("changed: %s", b)
	}
	if err := Edit(path, func(root *yaml.Node) error {
		if err := WithoutAliases(root); err != nil {
			return err
		}
		return takeOut(Get(root, "remotes"))
	}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "remotes:\n    pi:\n        destination: me@nas\nsettings:\n    a: 1\n" {
		t.Fatalf("%s", b)
	}
}
