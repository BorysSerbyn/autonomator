package programs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/names"
)

type Folder[T any] struct {
	Dir, Noun, Create string
	Read              func(dir string) (T, error)
	Check             func(name, from string, raw []byte) (file string, exes []string, err error)
	File, Broken      func(dir string) string
}

type FileError struct {
	Name, Path string
	Err        error
}

func (e *FileError) Error() string { return fmt.Sprintf("%s: %v", e.Path, e.Err) }
func (e *FileError) Unwrap() error { return e.Err }

type Set[T any] struct {
	Items  []T
	Errors []*FileError
}

func (f Folder[T]) Load() (*Set[T], error) {
	set := &Set[T]{}
	entries, err := os.ReadDir(f.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return set, nil
	}
	if err != nil {
		return nil, err
	}
	broken := f.Broken
	if broken == nil {
		broken = f.File
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(f.Dir, e.Name())
		x, err := f.Read(dir)
		if err != nil {
			set.Errors = append(set.Errors, &FileError{Name: e.Name(), Path: broken(dir), Err: err})
			continue
		}
		set.Items = append(set.Items, x)
	}
	return set, nil
}

func (f Folder[T]) Exists(name string) bool {
	info, err := os.Stat(filepath.Join(f.Dir, name))
	return err == nil && info.IsDir()
}

func (f Folder[T]) Add(name, from string, replace bool) (T, error) {
	raw, err := os.ReadFile(from)
	if err != nil {
		var none T
		return none, err
	}
	return f.Write(name, from, raw, replace)
}

func (f Folder[T]) Write(name, from string, raw []byte, replace bool) (T, error) {
	var none T
	file, exes, err := f.Check(name, from, raw)
	if err != nil {
		return none, err
	}
	switch exists := f.Exists(name); {
	case exists && !replace:
		return none, fmt.Errorf("%s %q already exists (%s); update it instead", f.Noun, name, filepath.Join(f.Dir, name))
	case !exists && replace:
		return none, fmt.Errorf("no %s %q to update; %s it instead", f.Noun, name, f.Create)
	}
	if err := install(f.Dir, name, file, raw, exes, replace); err != nil {
		return none, err
	}
	return f.Read(filepath.Join(f.Dir, name))
}

func (f Folder[T]) Delete(name string) (string, error) {
	if !names.Valid(name) || !f.Exists(name) {
		return "", fmt.Errorf("no %s %q", f.Noun, name)
	}
	dir := filepath.Join(f.Dir, name)
	return f.File(dir), os.RemoveAll(dir)
}

func install(store, name, file string, raw []byte, exes []string, replace bool) error {
	for _, exe := range exes {
		info, err := os.Stat(exe)
		switch {
		case err != nil:
			return fmt.Errorf("its executable: %w", err)
		case !info.Mode().IsRegular():
			return fmt.Errorf("its executable %s isn't a file", exe)
		case !IsExecutable(exe, info):
			return errors.New(notExecutable(exe))
		}
	}
	dir := filepath.Join(store, name)
	if err := os.MkdirAll(store, 0o700); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(store, "."+name+"-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	if err := os.WriteFile(filepath.Join(staging, file), raw, 0o600); err != nil {
		return err
	}
	for _, exe := range exes {
		copied := filepath.Join(staging, filepath.Base(exe))
		if err := copyFile(exe, copied, 0o700); err != nil {
			return err
		}
		if err := unquarantine(copied); err != nil {
			return fmt.Errorf("its copy: %w", err)
		}
	}
	if replace {
		old := staging + ".old"
		if err := os.Rename(dir, old); err != nil {
			return err
		}
		if err := os.Rename(staging, dir); err != nil {
			_ = os.Rename(old, dir)
			return err
		}
		_ = os.RemoveAll(old)
		return nil
	}
	return os.Rename(staging, dir)
}
