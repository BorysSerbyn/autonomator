package filelock

import (
	"errors"
	"os"
	"path/filepath"
)

var ErrHeld = errors.New("lock is held by another process")

func Lock(path string, wait bool) (func(), error) { return take(path, wait, false) }

func Shared(path string, wait bool) (func(), error) { return take(path, wait, true) }

func take(path string, wait, shared bool) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lock(f, wait, shared); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = unlock(f)
		_ = f.Close()
	}, nil
}
