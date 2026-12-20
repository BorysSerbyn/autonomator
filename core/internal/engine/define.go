package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/files"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type Defined struct {
	Path    string    `json:"path"`
	Warning said.Text `json:"warning"`
}

type defineAct struct {
	Store, Name string
	From        string
	Text        string
	Staged      string
	Replace     bool
}

func (a *App) define(ctx context.Context, s Store, name, from, text string, replace bool) (Defined, error) {
	x := defineAct{Store: s.Name(), Name: name, From: from, Text: text, Replace: replace}
	if text == "" {
		if err := x.readFrom(a, s); err != nil {
			return Defined{}, err
		}
		defer func() { _ = os.RemoveAll(x.Staged) }()
	}
	if a.graph != nil {
		return a.defineHere(ctx, x)
	}
	return requested[Defined](ctx, a, &x, io.Discard)
}

func (x *defineAct) readFrom(a *App, s Store) error {
	from, err := filepath.Abs(x.From)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	x.From, x.Text = from, string(raw)
	parsed, err := s.parse(x.Name, from, raw)
	if err != nil {
		return nil
	}
	if err := a.stagingAllowed(); err != nil {
		return err
	}
	x.Staged, err = s.stage(a, parsed)
	return err
}

func (a *App) defineHere(ctx context.Context, x defineAct) (Defined, error) {
	s := storeNamed(x.Store)
	if s == nil {
		return Defined{}, said.Errorf("no %s", said.NounOf(x.Store))
	}
	if x.Staged != "" && !stagedFor(s.folder(a.Layout), x.Name, x.Staged) {
		return Defined{}, fmt.Errorf("%s isn't a folder staged for %s", x.Staged, x.Name)
	}
	parsed, err := s.parse(x.Name, x.From, []byte(x.Text))
	if err != nil {
		return Defined{}, err
	}
	d, err := s.define(ctx, a, parsed, x.Staged, x.Replace)
	if err != nil {
		return d, err
	}
	return d, a.graph.loop.heldAgain(ctx)
}

func stagedFor(dir, name, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel) && strings.HasPrefix(filepath.Base(path), "."+name+"-")
}

func storeNamed(name string) Store {
	for _, s := range stores {
		if s.Name() == name {
			return s
		}
	}
	return nil
}

func (a *App) written(x Installation, staged string, replace, off bool) (string, error) {
	return a.writtenWith(x, staged, replace, off, nil)
}

func (a *App) writtenWith(x Installation, staged string, replace, off bool, values map[string]string) (string, error) {
	s, name := x.Store(), x.Name()
	c := &defined{x: x, staged: staged, off: off, values: values}
	if replace {
		if !s.Exists(a, name) {
			return "", said.Errorf("no %s %q to update; add it instead", said.NounOf(s.Name()), name)
		}
		_, c.was, _ = a.files.Read(s.file(a, name))
	}
	if err := a.change(c); err != nil {
		return "", err
	}
	return c.path, nil
}

type defined struct {
	x      Installation
	staged string
	was    string
	off    bool
	values map[string]string
	path   string
}

func (c *defined) apply(g *graph) error {
	return c.x.Store().node(g, c.x.Name()).installed().Define(g.app, c)
}

func (c *defined) changed(g *graph) []statustree.Node { return []statustree.Node{g.top()} }

func (in *Installed) Define(a *App, c *defined) error {
	if err := in.unchangedSince(a, c.was); err != nil {
		return err
	}
	x := c.x
	if err := a.configWritten(func() error { return in.setUp(a, c) }); err != nil {
		return err
	}
	path, touched, err := in.store.write(a, x, c.staged)
	a.files.Drop(touched...)
	if err != nil {
		if c.off {
			_ = a.configWritten(func() error {
				return (settings.Store{Path: a.Layout.Config()}).ResetPrefix(settingKey(x.Section(), in.name, ""))
			})
		}
		return err
	}
	a.files.Put(path, []byte(x.Source()))
	if c.staged != "" {
		a.files.HoldFolder(filepath.Dir(path))
	}
	c.path = path
	return (&secretsClaimed{Name: in.name}).apply(a.graph)
}

func (in *Installed) setUp(a *App, c *defined) error {
	st := settings.Store{Path: a.Layout.Config(), Extra: c.x.Settings()}
	if c.off {
		if _, err := st.Set(settingKey(c.x.Section(), in.name, "enabled"), "false"); err != nil {
			return err
		}
	}
	for k, v := range c.values {
		if _, err := st.Set(settingKey(c.x.Section(), in.name, "params."+k), v); err != nil {
			return err
		}
	}
	return nil
}

func (in *Installed) unchangedSince(a *App, was string) error {
	if was == "" {
		if why := a.NameTaken(in.name); !why.IsZero() {
			return &said.Error{Text: why}
		}
		return nil
	}
	path := in.store.file(a, in.name)
	raw, err := os.ReadFile(path)
	if err != nil || files.Hash(raw) != was {
		return said.Errorf("%s changed on disk while it was being replaced: try again", path)
	}
	return nil
}
