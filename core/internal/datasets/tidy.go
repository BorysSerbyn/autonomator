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

func (f Folder) stillAsFound(is Found, do func(root *os.Root) error) error {
	err := inside(string(f), func(root *os.Root) error {
		info, err := root.Lstat(is.Path)
		if err != nil || info.Size() != is.Size || !info.ModTime().Equal(is.ModifiedAt) {
			return err
		}
		if err := do(root); err != nil {
			return err
		}
		removeEmptied(root, path.Dir(is.Path))
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (f Folder) DeleteOverdue(is Found) error {
	return f.stillAsFound(is, func(root *os.Root) error { return root.Remove(is.Path) })
}

func (f Folder) SetAside(is Unfit) error {
	if is.Over {
		return f.DeleteOverdue(is.Found)
	}
	return f.setAside(is.Found)
}

func (f Folder) setAside(is Found) error {
	return f.stillAsFound(is, func(root *os.Root) error {
		to, err := freeToSetAside(root, is.Path)
		if err != nil {
			return err
		}
		return moveTo(root, is.Path, to)
	})
}

func (f Folder) PutAway(ctx context.Context, version int) error {
	made, err := f.copiesOf(version)
	if err != nil {
		return err
	}
	return f.eachIn(ctx, versionFolder(version), func(is Found, file string, e fs.DirEntry) error {
		for _, in := range made {
			its := path.Join(in, copiedFiles, file)
			if info, err := os.Lstat(f.at(its)); err == nil && e.Type().IsRegular() && info.Size() == is.Size && info.ModTime().Equal(is.ModifiedAt) {
				return f.stillAsFound(is, func(root *os.Root) error { return root.Rename(is.Path, its) })
			}
		}
		return f.setAside(is)
	})
}

func freeToSetAside(root *os.Root, from string) (string, error) {
	version, file, _ := strings.Cut(from, "/")
	to := path.Join(setAside, version, file)
	for i := 2; ; i++ {
		_, err := root.Lstat(to)
		if errors.Is(err, fs.ErrNotExist) {
			return to, nil
		}
		if err != nil {
			return "", err
		}
		to = path.Join(setAside, version+"-"+strconv.Itoa(i), file)
	}
}

func asideFrom(at string) (version int, file string) {
	in, file, _ := strings.Cut(at, "/")
	in, _, _ = strings.Cut(in, "-")
	version, _ = strconv.Atoi(strings.TrimPrefix(in, "v"))
	return version, file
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
	switch {
	case !e.Type().IsRegular():
		return notAFile(from)
	case by == nil || version != by.Version:
		return from + " is of another version"
	}
	why, err := f.whyUnfit(by.rules(), is, file)
	switch {
	case err != nil:
		return from + " can't be read: " + err.Error()
	case why == "":
		return from + " fits now"
	}
	return why
}
