package datasets

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
)

func (f Folder) MakeMove(m Move, whileHolding int) error {
	if all, err := f.versions(); err != nil || len(all) == 0 || all[0] != whileHolding {
		return err
	}
	err := inside(string(f), func(root *os.Root) error {
		info, err := root.Lstat(m.Path)
		if err != nil || info.Size() != m.Size || !info.ModTime().Equal(m.ModifiedAt) {
			return err
		}
		if m.Aside {
			err = putAside(root, m.Path)
		} else {
			err = root.Remove(m.Path)
		}
		if err == nil {
			removeEmptied(root, path.Dir(m.Path))
		}
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func putAside(root *os.Root, what string) error {
	top, rest, _ := strings.Cut(what, "/")
	to := path.Join(setAside, what)
	for i := 2; ; i++ {
		_, err := root.Lstat(to)
		if errors.Is(err, fs.ErrNotExist) {
			return moveTo(root, what, to)
		}
		if err != nil {
			return err
		}
		to = path.Join(setAside, top+"-"+strconv.Itoa(i), rest)
	}
}

func asideFrom(at string) (version int, file string) {
	top, rest, _ := strings.Cut(at, "/")
	top, _, _ = strings.Cut(top, "-")
	file, isItsFile := strings.CutPrefix(rest, itsFiles+"/")
	if !isItsFile {
		return 0, at
	}
	return versionOf(top), file
}

type Aside struct {
	In    string
	Files int
	Why   string
}

func (f Folder) WhatsSetAside(ctx context.Context, by *Definition) (Aside, error) {
	is := Aside{In: f.at(setAside)}
	err := f.eachIn(ctx, setAside, func(one Found, file string, e fs.DirEntry) error {
		if is.Files++; is.Files == 1 {
			is.Why = f.whySetAside(by, one, file, e)
		}
		return nil
	})
	return is, err
}

func (f Folder) whySetAside(by *Definition, is Found, from string, e fs.DirEntry) string {
	version, file := asideFrom(from)
	if by == nil || version != by.Version {
		return from + " was written beside what the dataset holds"
	}
	why, err := f.whyUnfit(by.rules(), is, file, e)
	switch {
	case err != nil:
		return from + " can't be read: " + err.Error()
	case why == "":
		return from + " would fit now"
	}
	return why
}
