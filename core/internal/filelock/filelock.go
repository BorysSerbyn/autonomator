package filelock

import (
	"errors"
	"os"
	"path/filepath"
)

var ErrHeld = errors.New("lock is held by another process")

func Lock(path string, wait bool) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lock(f, wait); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = unlock(f)
		_ = f.Close()
	}, nil
}

func Take(path string, shared bool) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return openLocked(path, shared)
}

func Held(path string) bool {
	f, err := Take(path, false)
	if err == nil {
		Drop(f)
	}
	return errors.Is(err, ErrHeld)
}

func Drop(f *os.File) {
	_ = dropLock(f)
	_ = f.Close()
}
