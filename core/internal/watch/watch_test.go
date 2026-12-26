package watch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type hearing func(line []byte)

func (h hearing) Write(line []byte) (int, error) {
	h(line)
	return len(line), nil
}

func TestWhatChangesOnceItSaysItsWatchingIsSaid(t *testing.T) {
	dir := t.TempDir()
	kept, added, gone := filepath.Join(dir, "a", "kept.yaml"), filepath.Join(dir, "b", "new.yaml"), filepath.Join(dir, "gone.yaml")
	write(t, kept, "one")
	write(t, gone, "x")
	want := []string{kept, added, gone}
	var heard []string
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	err := Print(ctx, hearing(func(line []byte) {
		var ev struct {
			Type string
			Data struct{ Paths []string }
		}
		must(t, json.Unmarshal(line, &ev))
		if ev.Type == "watching" {
			write(t, kept, "two, longer")
			write(t, added, "new")
			must(t, os.Remove(gone))
			return
		}
		heard = append(heard, ev.Data.Paths...)
		stop()
	}), func() []string { return []string{dir, filepath.Join(dir, "missing")} }, 10*time.Millisecond)
	must(t, err)
	slices.Sort(heard)
	if !slices.Equal(heard, want) {
		t.Fatalf("heard of %q, want %q", heard, want)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o700))
	must(t, os.WriteFile(path, []byte(text), 0o600))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
