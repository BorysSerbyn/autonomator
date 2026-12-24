package watch

import (
	"context"
	"fmt"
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
	var seen []string
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = Poll(ctx, []string{dir, filepath.Join(dir, "missing")}, 10*time.Millisecond, func(paths []string) error {
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, paths...)
			return nil
		})
	}()
	saw := func() []string {
		mu.Lock()
		defer mu.Unlock()
		got := slices.DeleteFunc(slices.Clone(seen), isSentinel)
		slices.Sort(got)
		return got
	}
	for i := 0; ; i++ {
		if i == 500 {
			t.Fatal("no poll was seen")
		}
		write(t, filepath.Join(dir, fmt.Sprintf("sentinel-%d", i)), "")
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		polled := slices.ContainsFunc(seen, isSentinel)
		mu.Unlock()
		if polled {
			break
		}
	}
	added := filepath.Join(dir, "b", "new.yaml")
	must(t, os.MkdirAll(filepath.Dir(added), 0o700))
	moveIn(t, added, "new")
	moveIn(t, kept, "two, longer")
	must(t, os.Remove(gone))
	want := []string{kept, added, gone}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if slices.Equal(saw(), want) {
			return
		}
	}
	t.Fatalf("saw %+v, want %+v", saw(), want)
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

func moveIn(t *testing.T, path, text string) {
	t.Helper()
	staged := filepath.Join(t.TempDir(), "staged")
	must(t, os.WriteFile(staged, []byte(text), 0o600))
	must(t, os.Rename(staged, path))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func isSentinel(path string) bool { return strings.HasPrefix(filepath.Base(path), "sentinel-") }
