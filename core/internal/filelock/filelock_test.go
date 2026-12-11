package filelock

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := Lock(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(path, false); !errors.Is(err, ErrHeld) {
		t.Fatalf("second lock: %v, want ErrHeld", err)
	}
	unlock()
	again, err := Lock(path, false)
	if err != nil {
		t.Fatalf("after unlock: %v", err)
	}
	again()
}

func TestTakenLocks(t *testing.T) {
	for _, c := range []struct {
		first, second bool
		held          bool
	}{
		{first: true, second: true, held: false},
		{first: true, second: false, held: true},
		{first: false, second: true, held: true},
	} {
		path := filepath.Join(t.TempDir(), "x.lock")
		f, err := Take(path, c.first)
		if err != nil {
			t.Fatal(err)
		}
		second, err := Take(path, c.second)
		if held := errors.Is(err, ErrHeld); held != c.held {
			t.Errorf("shared %v, then shared %v: held %v, want %v (%v)", c.first, c.second, held, c.held, err)
		}
		if err == nil {
			Drop(second)
		}
		Drop(f)
	}
}
