package filelock

import (
	"errors"
	"path/filepath"
	"sync"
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

func TestAskingWhetherALockIsHeldDoesntHoldItForAnotherAsking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	var asking sync.WaitGroup
	for range 8 {
		asking.Go(func() {
			for range 500 {
				if Held(path) {
					t.Error("nobody holds it, and it's said to be held")
					return
				}
			}
		})
	}
	asking.Wait()
	unlock, err := Lock(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if !Held(path) {
		t.Fatal("it's held, and it's said not to be")
	}
}
