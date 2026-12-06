package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
)

func TestFileStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	path := filepath.Join(dir, "secrets.json")
	f := InFile(path)
	if _, err := f.Get("a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get from no file: %v", err)
	}
	if keys, err := f.(Lister).Keys(); err != nil || len(keys) != 0 {
		t.Fatalf("Keys of no file: %v %v", keys, err)
	}
	if err := f.Set("b", "two\nlines"); err != nil {
		t.Fatal(err)
	}
	if err := f.Set("a", "one"); err != nil {
		t.Fatal(err)
	}
	if v, err := f.Get("b"); err != nil || v != "two\nlines" {
		t.Fatalf("Get b = %q, %v", v, err)
	}
	if keys, _ := f.(Lister).Keys(); !slices.Equal(keys, []string{"a", "b"}) {
		t.Fatalf("Keys = %v", keys)
	}
	if err := f.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if err := f.Delete("a"); err != nil {
		t.Fatalf("deleting a key that's gone: %v", err)
	}
	if _, err := f.Get("a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after Delete: %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	for path, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %o", path, info.Mode().Perm(), err, want)
		}
	}
}

func TestFileStoreKeepsConcurrentWrites(t *testing.T) {
	f := InFile(filepath.Join(t.TempDir(), "secrets.json"))
	var wg sync.WaitGroup
	keys := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	for _, k := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.Set(k, k); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got, _ := f.(Lister).Keys(); !slices.Equal(got, keys) {
		t.Errorf("Keys = %v", got)
	}
}
