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

func Stage(store, name string, exes []string) (string, error) {
	for _, exe := range exes {
		info, err := os.Stat(exe)
		switch {
		case err != nil:
			return "", fmt.Errorf("its executable: %w", err)
		case !info.Mode().IsRegular():
			return "", fmt.Errorf("its executable %s isn't a file", exe)
		case !IsExecutable(exe, info):
			return "", errors.New(notExecutable(exe))
		}
	}
	if err := os.MkdirAll(store, 0o700); err != nil {
		return "", err
	}
	staged, err := os.MkdirTemp(store, "."+name+"-")
	if err != nil {
		return "", err
	}
	for _, exe := range exes {
		copied := filepath.Join(staged, filepath.Base(exe))
		if err = copyFile(exe, copied, 0o700); err == nil {
			err = unquarantine(copied)
		}
		if err != nil {
			_ = os.RemoveAll(staged)
			return "", fmt.Errorf("its copy: %w", err)
		}
	}
	return staged, nil
}

func Place(staged, store, name, file string, text []byte) error {
	defer func() { _ = os.RemoveAll(staged) }()
	if err := os.WriteFile(filepath.Join(staged, file), text, 0o600); err != nil {
		return err
	}
	dir, old := filepath.Join(store, name), staged+".old"
	if err := os.Rename(dir, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(staged, dir); err != nil {
		_ = os.Rename(old, dir)
		return err
	}
	return os.RemoveAll(old)
}

func Remove(store, name string) error {
	if !names.OfAFolder(name) {
		return fmt.Errorf("%q isn't a name", name)
	}
	return os.RemoveAll(filepath.Join(store, name))
}

func IsFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func IsFolder(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

func Folders(dir string) ([]string, error) { return entries(dir, fs.DirEntry.IsDir) }

func Files(dir string) ([]string, error) {
	return entries(dir, func(e fs.DirEntry) bool { return e.Type().IsRegular() })
}

func entries(dir string, kept func(fs.DirEntry) bool) ([]string, error) {
	all, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, e := range all {
		if !strings.HasPrefix(e.Name(), ".") && kept(e) {
			out = append(out, e.Name())
		}
	}
	return out, err
}

func OnDisk(files ...string) (string, error) {
	var there strings.Builder
	var errs []error
	for _, path := range files {
		info, err := os.Lstat(path)
		if err == nil && info.Mode().IsRegular() {
			fmt.Fprintf(&there, "%s %d %d\n", path, info.Size(), info.ModTime().UnixNano())
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return there.String(), errors.Join(errs...)
}

func FolderOnDisk(dir string) (string, error) {
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir():
		return "", nil
	case err != nil:
		return "", err
	}
	files, err := Files(dir)
	for i, f := range files {
		files[i] = filepath.Join(dir, f)
	}
	there, unread := OnDisk(files...)
	return dir + "\n" + there, errors.Join(err, unread)
}

func TreeOnDisk(dir string) (string, error) {
	if info, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return "", nil
	}
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			files = append(files, path)
		}
		return err
	})
	there, unread := OnDisk(files...)
	return dir + "\n" + there, errors.Join(err, unread)
}

func Unread(what, path string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("its %s %s is missing: add it again", what, path)
	}
	return fmt.Errorf("its %s can't be read: %w", what, err)
}
