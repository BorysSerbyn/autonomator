package sysenv

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func TestOnlyAFolderThatsThereIsOne(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{dir: true, file: false, filepath.Join(dir, "gone"): false} {
		if is := IsAFolder(path); is != want {
			t.Errorf("%s: %t", path, is)
		}
	}
}

func TestAnAnswerIsWaitedForWhileItsAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		never := make(chan bool)
		defer close(never)
		hangs, began := func() bool { return <-never }, time.Now()
		asked := func() bool { return time.Since(began) < time.Minute }
		if is, err := WhileAsked(t.Context(), func() bool { time.Sleep(30 * time.Second); return true }, asked); !is || err != nil {
			t.Fatalf("answered within the time: %t, %v", is, err)
		}
		if _, err := WhileAsked(t.Context(), hangs, asked); !errors.Is(err, ErrNotAsked) || time.Since(began) != time.Minute {
			t.Fatalf("no longer asked for: %v after %s", err, time.Since(began))
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if _, err := WhileAsked(ctx, hangs, asked); !errors.Is(err, context.Canceled) {
			t.Fatalf("stopped: %v", err)
		}
	})
}
