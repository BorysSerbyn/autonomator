package atomicfile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
)

func Write(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Close(), os.Chmod(tmp, 0o600)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := replace(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return Write(path, b)
}

func Locked(path string, fn func() error) error {
	unlock, err := filelock.Lock(path+".lock", true)
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

func UpdateJSON[T any](path string, load func(path string) (T, error), change func(T) error) error {
	return Locked(path, func() error {
		v, err := load(path)
		if err != nil {
			return err
		}
		if err := change(v); err != nil {
			return err
		}
		return WriteJSON(path, v)
	})
}
