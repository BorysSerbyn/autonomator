package watch

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPoll(t *testing.T) {
	dir := t.TempDir()
	kept, gone := filepath.Join(dir, "a", "kept.yaml"), filepath.Join(dir, "gone.yaml")
	write(t, kept, "one")
	write(t, gone, "x")
	var mu sync.Mutex
	var seen []Change
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = Poll(ctx, []string{dir, filepath.Join(dir, "missing")}, 10*time.Millisecond, func(c Change) error {
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, c)
			return nil
		})
	}()
	time.Sleep(50 * time.Millisecond)
	added := filepath.Join(dir, "b", "new.yaml")
	write(t, added, "new")
	write(t, kept, "two, longer")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	want := []Change{{kept, Changed}, {added, Added}, {gone, Removed}}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		got := slices.Clone(seen)
		mu.Unlock()
		slices.SortFunc(got, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
		if slices.Equal(got, want) {
			return
		}
	}
	t.Fatalf("saw %+v, want %+v", seen, want)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
