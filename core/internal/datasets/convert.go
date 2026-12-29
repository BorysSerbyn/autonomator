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
	"strconv"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const (
	copiedFiles = "files"
	copyStamp   = "20060102T150405Z"
)

func copyOf(version int, at time.Time) string {
	return versionFolder(version) + "-" + at.UTC().Format(copyStamp)
}

func copyMadeAt(name string) (time.Time, bool) {
	_, stamp, _ := strings.Cut(name, "-")
	at, err := time.Parse(copyStamp, stamp)
	return at, err == nil
}

type Conversion struct {
	in      Folder
	from    int
	to      Definition
	written *Definition
}

func (f Folder) Convert(ctx context.Context, from int, writtenBy *Definition, to Definition) (*Conversion, error) {
	c := &Conversion{f, from, to, writtenBy}
	c.Discard()
	err := c.converts(ctx)
	if err != nil {
		c.Discard()
	}
	return c, err
}

func (c *Conversion) Discard() { _ = os.RemoveAll(c.working()) }

func (c *Conversion) working() string { return c.in.at(converting) }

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
	if err := os.MkdirAll(c.working(), 0o700); err != nil {
		return nil, err
	}
	was = map[string]time.Time{}
	return was, c.in.eachIn(ctx, versionFolder(c.from), func(is Found, file string, e fs.DirEntry) error {
		if !e.Type().IsRegular() {
			return nil
		}
		was[file] = is.ModifiedAt
		return copyWithItsTime(c.in.at(is.Path), c.in.at(path.Join(converting, file)), is.ModifiedAt)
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
		Dir: c.working(), Env: programs.Environment(home, "", nil)})
	return err
}

func (c *Conversion) checks(ctx context.Context, was map[string]time.Time, began time.Time) error {
	rules := c.to.rules()
	return c.in.eachIn(ctx, converting, func(is Found, file string, e fs.DirEntry) error {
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

func (c *Conversion) TakeEffect() error {
	from, to, kept := c.in.Of(c.from), c.in.Of(c.to.Version), c.in.at(path.Join(copies, copyOf(c.from, time.Now())))
	switch holds, err := holdsAFile(to); {
	case err != nil:
		return err
	case holds:
		return fmt.Errorf("something put files in %s meanwhile", to)
	}
	if err := errors.Join(os.RemoveAll(to), os.MkdirAll(kept, 0o700)); err != nil {
		return err
	}
	if c.written != nil {
		if err := os.WriteFile(filepath.Join(kept, File), []byte(c.written.Source()), 0o600); err != nil {
			return err
		}
	}
	if err := os.Rename(c.working(), to); err != nil {
		return errors.Join(err, os.RemoveAll(kept))
	}
	if err := os.Rename(from, filepath.Join(kept, copiedFiles)); err != nil {
		return errors.Join(err, os.Rename(to, c.working()), os.RemoveAll(kept))
	}
	return nil
}
