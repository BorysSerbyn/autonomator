package programs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Folder is a folder of things each kept in a folder of its own, the app's
// copy of what I added: programs, hooks and watchers. What loading, adding
// and deleting them shares; each package says how one is read.
type Folder[T any] struct {
	// Dir is the folder; Noun what it keeps (program, hook, watcher), and
	// Create the verb that adds one, for messages.
	Dir, Noun, Create string
	// Read reads the one in its folder dir.
	Read func(dir string) (T, error)
	// Check validates the file at from (raw is its content) as name's, and
	// says which file it's kept as and the executable copied beside it (none:
	// "").
	Check func(name, from string, raw []byte) (file, exe string, err error)
	// File is the file of the one in dir, which Delete returns; Broken the
	// path an error loading it names (nil: File).
	File, Broken func(dir string) string
}

// FileError is one that couldn't be loaded. Others still load.
type FileError struct {
	Name, Path string
	Err        error
}

func (e *FileError) Error() string { return fmt.Sprintf("%s: %v", e.Path, e.Err) }
func (e *FileError) Unwrap() error { return e.Err }

// Set is the content of a folder: what loads, sorted by name, and what
// doesn't (skipped).
type Set[T any] struct {
	Items  []T
	Errors []*FileError
}

// Load reads the folder: each one loads independently, and a missing folder
// has none.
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
			continue // staging folders are hidden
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

// Exists reports whether the folder has one, loadable or not, named name.
func (f Folder[T]) Exists(name string) bool {
	info, err := os.Stat(filepath.Join(f.Dir, name))
	return err == nil && info.IsDir()
}

// Add copies what the file at from describes, and the executable it names,
// into the folder as name: a new one, or (replace) in place of the one
// there. Nothing changes if it fails.
func (f Folder[T]) Add(name, from string, replace bool) (T, error) {
	var none T
	raw, err := os.ReadFile(from)
	if err != nil {
		return none, err
	}
	file, exe, err := f.Check(name, from, raw)
	if err != nil {
		return none, err
	}
	switch exists := f.Exists(name); {
	case exists && !replace:
		return none, fmt.Errorf("%s %q already exists (%s); update it instead", f.Noun, name, filepath.Join(f.Dir, name))
	case !exists && replace:
		return none, fmt.Errorf("no %s %q to update; %s it instead", f.Noun, name, f.Create)
	}
	if err := install(f.Dir, name, file, raw, exe, replace); err != nil {
		return none, err
	}
	return f.Read(filepath.Join(f.Dir, name))
}

// Delete removes one's folder (a broken one too) and returns its file's
// path.
func (f Folder[T]) Delete(name string) (string, error) {
	if !nameRE.MatchString(name) || !f.Exists(name) {
		return "", fmt.Errorf("no %s %q", f.Noun, name)
	}
	dir := filepath.Join(f.Dir, name)
	return f.File(dir), os.RemoveAll(dir)
}

// install puts a folder store/name in place holding the description file
// (file, with raw as its content) and a copy of the executable exe (none
// when exe is empty: a hook's prompt has none): a new folder, or (replace)
// in place of the one there. It's staged in a hidden folder and moved into
// place, so nothing changes if it fails.
func install(store, name, file string, raw []byte, exe string, replace bool) error {
	if exe != "" {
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
	if exe != "" {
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
