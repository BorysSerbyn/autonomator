package datasets

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

const (
	itsFiles  = "files"
	converted = "converted.json"
)

func versionFolder(version int) string { return "v" + strconv.Itoa(version) }

func versionOf(folder string) int {
	v, _ := strconv.Atoi(strings.TrimPrefix(folder, "v"))
	if v < 1 || folder != versionFolder(v) {
		return 0
	}
	return v
}

func (f Folder) of(version int) string { return filepath.Join(string(f), versionFolder(version)) }

func (f Folder) filesOf(version int) string { return filepath.Join(f.of(version), itsFiles) }

func (f Folder) versions() (newestFirst []int, err error) {
	all, err := os.ReadDir(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	for _, e := range all {
		v := versionOf(e.Name())
		if v == 0 || !e.IsDir() {
			continue
		}
		switch _, unread := os.Lstat(filepath.Join(f.of(v), File)); {
		case unread == nil:
			newestFirst = append(newestFirst, v)
		case !errors.Is(unread, fs.ErrNotExist):
			err = errors.Join(err, unread)
		}
	}
	slices.SortFunc(newestFirst, func(a, b int) int { return b - a })
	return newestFirst, err
}

type Held struct {
	Version     int
	Rules       *Definition
	Empty       bool
	ConvertedAt time.Time
}

func (h *Held) Same(as *Held) bool {
	if h == nil || as == nil {
		return h == as
	}
	return h.Version == as.Version && h.Empty == as.Empty && h.ConvertedAt.Equal(as.ConvertedAt) && sameSource(h.Rules, as.Rules)
}

func sameSource(a, b *Definition) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Source() == b.Source()
}

func (h *Held) Fits(d Definition) bool {
	return h != nil && h.Rules != nil && h.Rules.SameRules(d)
}

func (f Folder) Held() (*Held, error) {
	all, err := f.versions()
	if err != nil || len(all) == 0 {
		return nil, err
	}
	h := &Held{Version: all[0]}
	if h.Rules, err = f.rulesOf(h.Version); err != nil {
		return nil, err
	}
	holds, err := holdsAFile(f.filesOf(h.Version))
	if err != nil {
		return nil, err
	}
	h.Empty = !holds
	if h.ConvertedAt, err = f.convertedAt(h.Version); err != nil {
		return nil, err
	}
	return h, nil
}

func (f Folder) rulesOf(version int) (*Definition, error) {
	raw, err := os.ReadFile(filepath.Join(f.of(version), File))
	if err != nil {
		return nil, err
	}
	by, unfit := Parse(filepath.Base(string(f)), File, string(raw))
	if unfit != nil || by.Version != version {
		return nil, nil
	}
	return &by, nil
}

func (f Folder) convertedAt(version int) (time.Time, error) {
	info, err := os.Stat(filepath.Join(f.of(version), converted))
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}

func (h *Held) NeedsRules(d Definition, look *Look) bool {
	switch {
	case h == nil:
		return true
	case h.Version != d.Version:
		return h.Empty
	case h.Rules != nil && h.Rules.Source() == d.Source():
		return false
	}
	return h.Fits(d) || look.AllFits(d)
}

func (f Folder) WriteRules(d Definition) error {
	held, err := f.Held()
	if err != nil {
		return err
	}
	if held != nil && held.Rules != nil && held.Rules.Source() == d.Source() {
		return nil
	}
	if held != nil && held.Version != d.Version {
		if !held.Empty {
			return fmt.Errorf("it holds files of version %d", held.Version)
		}
		if err := f.forget(held.Version); err != nil {
			return err
		}
		if held, err = f.Held(); held != nil || err != nil {
			return err
		}
	}
	return atomicfile.Write(filepath.Join(f.of(d.Version), File), []byte(d.Source()))
}

func (f Folder) forget(version int) error {
	for _, file := range []string{converted, File} {
		if err := os.Remove(filepath.Join(f.of(version), file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	removeEmptyFolders(f.of(version))
	return nil
}

func removeEmptyFolders(dir string) {
	in, _ := os.ReadDir(dir)
	for _, e := range in {
		if e.IsDir() {
			removeEmptyFolders(filepath.Join(dir, e.Name()))
		}
	}
	_ = os.Remove(dir)
}
