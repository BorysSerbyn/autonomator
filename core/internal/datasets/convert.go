package datasets

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const (
	copiedFiles = "files"
	copyStamp   = "20060102T150405.000Z"
)

func copyOf(version int, at time.Time) string {
	return versionFolder(version) + "-" + at.UTC().Format(copyStamp)
}

func copyMadeAt(name string) (time.Time, bool) {
	_, stamp, _ := strings.Cut(name, "-")
	at, err := time.Parse(copyStamp, stamp)
	return at, err == nil
}

func (f Folder) copiesOf(version int) (made []string, err error) {
	all, err := os.ReadDir(f.at(copies))
	for _, e := range all {
		if _, isOne := copyMadeAt(e.Name()); isOne && e.IsDir() && strings.HasPrefix(e.Name(), versionFolder(version)+"-") {
			made = append(made, path.Join(copies, e.Name()))
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return made, err
}

func (f Folder) LastCopy(version int) string {
	made, _ := f.copiesOf(version)
	return path.Base(slices.Max(append(made, "")))
}

func (f Folder) wasConverted(version int) bool {
	made, _ := f.copiesOf(version)
	return slices.ContainsFunc(made, func(in string) bool {
		holds, _ := holdsAFile(f.at(path.Join(in, copiedFiles)))
		return holds
	})
}

type Conversion struct {
	in      Folder
	from    int
	to      Definition
	written *Definition
	working string
}

func (f Folder) Convert(ctx context.Context, from int, writtenBy *Definition, to Definition) (*Conversion, error) {
	left, _ := os.ReadDir(string(f))
	for _, e := range left {
		if strings.HasPrefix(e.Name(), converting) {
			_ = os.RemoveAll(f.at(e.Name()))
		}
	}
	working, err := os.MkdirTemp(string(f), converting+"*")
	if err != nil {
		return nil, err
	}
	c := &Conversion{f, from, to, writtenBy, filepath.Base(working)}
	if err := c.converts(ctx); err != nil {
		c.Discard()
		return nil, err
	}
	return c, nil
}

func (c *Conversion) Discard() { _ = os.RemoveAll(c.in.at(c.working)) }

func (c *Conversion) made() string   { return path.Join(c.working, copiedFiles) }
func (c *Conversion) copied() string { return path.Join(c.working, "copy") }

func (c *Conversion) converts(ctx context.Context) error {
	began := time.Now()
	was, err := c.copies(ctx)
	if err != nil {
		return fmt.Errorf("its files can't be copied: %w", err)
	}
	if err := c.runs(ctx); err != nil {
		return fmt.Errorf("its migrate script failed: %w", err)
	}
	return c.checks(ctx, was, began)
}

func (c *Conversion) copies(ctx context.Context) (was map[string]time.Time, err error) {
	kept := path.Join(c.copied(), copiedFiles)
	if err := errors.Join(os.MkdirAll(c.in.at(kept), 0o700), os.MkdirAll(c.in.at(c.made()), 0o700)); err != nil {
		return nil, err
	}
	if c.written != nil {
		if err := os.WriteFile(c.in.at(path.Join(c.copied(), File)), []byte(c.written.Source()), 0o600); err != nil {
			return nil, err
		}
	}
	was = map[string]time.Time{}
	return was, c.in.eachIn(ctx, versionFolder(c.from), func(is Found, file string, e fs.DirEntry) error {
		if !e.Type().IsRegular() {
			return nil
		}
		was[file] = is.ModifiedAt
		its := c.in.at(path.Join(kept, file))
		if err := copyWithItsTime(c.in.at(is.Path), its, is.ModifiedAt); err != nil {
			return err
		}
		return copyWithItsTime(its, c.in.at(path.Join(c.made(), file)), is.ModifiedAt)
	})
}

func copyWithItsTime(from, to string, modifiedAt time.Time) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Chtimes(to, modifiedAt, modifiedAt)
}

func (c *Conversion) runs(ctx context.Context) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	_, err = programs.Exec(ctx, programs.Invocation{Executable: c.to.Migrate, Checksum: c.to.Checksum, Args: []string{strconv.Itoa(c.from)},
		Dir: c.in.at(c.made()), Env: programs.Environment(home, "", nil)})
	return err
}

func (c *Conversion) checks(ctx context.Context, was map[string]time.Time, began time.Time) error {
	rules := c.to.rules()
	return c.in.eachIn(ctx, c.made(), func(is Found, file string, e fs.DirEntry) error {
		if !e.Type().IsRegular() {
			return errors.New("after its migrate script ran, " + notAFile(file))
		}
		k, err := c.to.kindOfFile(file)
		why := ""
		if err == nil {
			why, err = c.in.whyUnfit(rules, is, file)
		}
		if why = cmp.Or(why, textOf(err)); why != "" {
			return errors.New("after its migrate script ran, " + why)
		}
		if at, kept := was[file]; kept {
			return os.Chtimes(c.in.at(is.Path), at, at)
		}
		if k.Keep > 0 && is.ModifiedAt.After(began) {
			return fmt.Errorf("its migrate script made %s, which is kept %s from when it was last written, and that would start over: have the script give it the time of the file it's made from (touch -r)", file, k.KeptFor())
		}
		return nil
	})
}

func textOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (c *Conversion) TakeEffect(ctx context.Context) error {
	to, kept := c.in.Of(c.to.Version), c.in.at(path.Join(copies, copyOf(c.from, time.Now())))
	if err := c.in.PutAway(ctx, c.to.Version); err != nil {
		return err
	}
	removeEmptyFolders(to)
	if err := errors.Join(os.MkdirAll(c.in.at(copies), 0o700), os.Rename(c.in.at(c.copied()), kept)); err != nil {
		return err
	}
	if err := os.Rename(c.in.at(c.made()), to); err != nil {
		return errors.Join(err, os.RemoveAll(kept))
	}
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
