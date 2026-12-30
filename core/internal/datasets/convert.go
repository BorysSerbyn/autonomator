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

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

type Conversion struct {
	in      Folder
	from    int
	to      Definition
	working string
	were    []Found
}

func (f Folder) Convert(ctx context.Context, from int, to Definition) (*Conversion, error) {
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
	c := &Conversion{in: f, from: from, to: to, working: filepath.Base(working)}
	if err := c.converts(ctx); err != nil {
		c.Discard()
		return nil, err
	}
	return c, nil
}

func (c *Conversion) Discard() { _ = os.RemoveAll(c.in.at(c.working)) }

func (c *Conversion) made() string { return path.Join(c.working, itsFiles) }

func (c *Conversion) converts(ctx context.Context) error {
	began := time.Now()
	was, err := c.copies(ctx)
	if err != nil {
		return fmt.Errorf("its files can't be copied: %w", err)
	}
	if err := c.runs(ctx); err != nil {
		return fmt.Errorf("its migrate script failed: %w", err)
	}
	if err := c.checks(ctx, was, began); err != nil {
		return err
	}
	return os.WriteFile(c.in.at(path.Join(c.working, File)), []byte(c.to.Source()), 0o600)
}

func (c *Conversion) copies(ctx context.Context) (was map[string]time.Time, err error) {
	if err := os.Mkdir(c.in.at(c.made()), 0o700); err != nil {
		return nil, err
	}
	was = map[string]time.Time{}
	return was, c.in.eachIn(ctx, path.Join(versionFolder(c.from), itsFiles), func(is Found, file string, e fs.DirEntry) error {
		if !e.Type().IsRegular() {
			return nil
		}
		was[file] = is.ModifiedAt
		c.were = append(c.were, is)
		return copyWithItsTime(c.in.at(is.Path), c.in.at(path.Join(c.made(), file)), is.ModifiedAt)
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
		why, err := c.in.whyUnfit(rules, is, file, e)
		if err != nil {
			return err
		}
		if why != "" {
			return errors.New("after its migrate script ran, " + why)
		}
		if at, kept := was[file]; kept {
			return os.Chtimes(c.in.at(is.Path), at, at)
		}
		if k, _ := c.to.kindOfFile(file); k.Keep > 0 && is.ModifiedAt.After(began) {
			return fmt.Errorf("its migrate script made %s, which is kept %s from when it was last written, and that would start over: have the script give it the time of the file it's made from (touch -r)", file, k.KeptFor())
		}
		return nil
	})
}

func (c *Conversion) TakeEffect() error {
	if all, err := c.in.versions(); err != nil || len(all) == 0 || all[0] != c.from {
		return cmp.Or(err, fmt.Errorf("what it holds isn't version %d any more", c.from))
	}
	to, record := c.in.of(c.to.Version), filepath.Join(c.in.of(c.from), converted)
	if _, err := os.Lstat(to); err == nil {
		if err := inside(string(c.in), func(root *os.Root) error { return putAside(root, versionFolder(c.to.Version)) }); err != nil {
			return err
		}
	}
	if err := atomicfile.WriteJSON(record, c.were); err != nil {
		return err
	}
	if err := os.Rename(c.in.at(c.working), to); err != nil {
		return errors.Join(err, os.Remove(record))
	}
	return nil
}
