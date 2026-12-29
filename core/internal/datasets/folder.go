package datasets

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type Folder string

type Entry struct {
	Kind       string    `json:"kind" desc:"Kind is which of the dataset's kinds of file it is."`
	Path       string    `json:"path" desc:"Path is its path in the dataset, which the other datasets files commands take."`
	Size       int64     `json:"size" desc:"Size is in bytes."`
	ModifiedAt time.Time `json:"modifiedAt" desc:"ModifiedAt is when it was last written."`
}

func versionFolder(version int) string { return "v" + strconv.Itoa(version) }

func (f Folder) Of(version int) string { return filepath.Join(string(f), versionFolder(version)) }

func (f Folder) Version(last int) (int, error) {
	holding, err := f.versions()
	switch {
	case len(holding) == 0:
		return 0, err
	case len(holding) > 1 && slices.Contains(holding, last) && !f.wasConverted(last):
		return last, err
	}
	return holding[0], err
}

func (f Folder) versions() (holding []int, err error) {
	all, err := os.ReadDir(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	for _, e := range all {
		v, _ := strconv.Atoi(strings.TrimPrefix(e.Name(), "v"))
		if v < 1 || !e.IsDir() || e.Name() != versionFolder(v) {
			continue
		}
		holds, unread := holdsAFile(f.Of(v))
		if holds || unread != nil {
			holding = append(holding, v)
		}
		err = errors.Join(err, unread)
	}
	slices.SortFunc(holding, func(a, b int) int { return b - a })
	return holding, err
}

func holdsAFile(dir string) (holds bool, err error) {
	err = filepath.WalkDir(dir, unlessGone(func(_ string, e fs.DirEntry) error {
		if e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".") {
			holds = true
			return fs.SkipAll
		}
		return nil
	}))
	return holds, err
}

func unlessGone(visit func(file string, e fs.DirEntry) error) fs.WalkDirFunc {
	return func(file string, e fs.DirEntry, err error) error {
		if err == nil {
			err = visit(file, e)
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
}

func (f Folder) Writable(version int) error {
	for _, dir := range []string{string(f), f.Of(version)} {
		if err := writable(dir); err != nil {
			return err
		}
	}
	return nil
}

func writable(dir string) error {
	switch info, err := os.Stat(dir); {
	case errors.Is(err, fs.ErrNotExist) && dir != filepath.Dir(dir):
		return writable(filepath.Dir(dir))
	case err != nil:
		return err
	case !info.IsDir():
		return fmt.Errorf("%s isn't a folder", dir)
	}
	if err := sysenv.Writable(dir); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	return nil
}

func (f Folder) within(d Definition, do func(root *os.Root) error) error {
	return inside(f.Of(d.Version), do)
}

func inside(dir string, do func(root *os.Root) error) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return do(root)
}

func (f Folder) List(d Definition, like string) ([]Entry, error) {
	if _, err := path.Match(like, ""); err != nil {
		return nil, fmt.Errorf("%s isn't a pattern, such as captures/2026-01-31/*.json", like)
	}
	out := []Entry{}
	err := f.within(d, func(root *os.Root) error {
		return fs.WalkDir(root.FS(), ".", unlessGone(func(file string, e fs.DirEntry) error {
			if !e.Type().IsRegular() {
				return nil
			}
			k, stranger := d.kindOfFile(file)
			if is, _ := path.Match(like, file); stranger != nil || like != "" && !is {
				return nil
			}
			info, err := e.Info()
			if err == nil {
				out = append(out, Entry{Kind: k.Name, Path: file, Size: info.Size(), ModifiedAt: info.ModTime()})
			}
			return err
		}))
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return out, err
}

func (f Folder) Read(d Definition, file string) (content []byte, err error) {
	if _, err := d.kindOfFile(file); err != nil {
		return nil, err
	}
	err = f.within(d, func(root *os.Root) error {
		info, err := root.Stat(file)
		if err != nil {
			return err
		}
		if err := CheckSize(info.Size()); err != nil {
			return fmt.Errorf("%s %w", file, err)
		}
		content, err = root.ReadFile(file)
		return err
	})
	if err != nil {
		return nil, d.orNoFile(file, err)
	}
	_, err = d.Fits(file, content)
	return content, err
}

func (d Definition) orNoFile(file string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s has no file %s", d.Name(), file)
	}
	return err
}

func (f Folder) Stage(content []byte) (staged string, err error) {
	if err := os.MkdirAll(string(f), 0o700); err != nil {
		return "", err
	}
	to, err := os.CreateTemp(string(f), writing+"*")
	if err != nil {
		return "", err
	}
	staged = filepath.Base(to.Name())
	_, err = to.Write(content)
	if err = errors.Join(err, to.Close()); err != nil {
		f.Unstage(staged)
	}
	return staged, err
}

func (f Folder) Unstage(staged string) { _ = os.Remove(filepath.Join(string(f), staged)) }

func (f Folder) Place(d Definition, file, staged string) error {
	return inside(string(f), func(root *os.Root) error { return moveTo(root, staged, path.Join(versionFolder(d.Version), file)) })
}

func moveTo(root *os.Root, from, to string) error {
	if err := root.MkdirAll(path.Dir(to), 0o700); err != nil {
		return err
	}
	return root.Rename(from, to)
}

func (f Folder) Delete(d Definition, file string) error {
	if _, err := d.kindOfFile(file); err != nil {
		return err
	}
	return d.orNoFile(file, f.within(d, func(root *os.Root) error {
		if err := root.Remove(file); err != nil {
			return err
		}
		removeEmptied(root, path.Dir(file))
		return nil
	}))
}

func removeEmptied(root *os.Root, dir string) {
	for dir != "." && root.Remove(dir) == nil {
		dir = path.Dir(dir)
	}
}
