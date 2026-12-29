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
	return f.stillAsFound(is.Found, func(root *os.Root) error {
		to, err := freeName(root, path.Join(setAside, is.Path))
		if err != nil {
			return err
		}
		return moveTo(root, is.Path, to)
	})
}

func freeName(root *os.Root, file string) (string, error) {
	ext := path.Ext(file)
	name := file
	for i := 2; ; i++ {
		_, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			return name, nil
		}
		if err != nil {
			return "", err
		}
		name = strings.TrimSuffix(file, ext) + "-" + strconv.Itoa(i) + ext
	}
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
	version, file, _ := strings.Cut(from, "/")
	switch {
	case !e.Type().IsRegular():
		return notAFile(from)
	case by == nil || version != versionFolder(by.Version):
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
