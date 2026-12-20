package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"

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
	Replace     bool
}

func (a *App) define(ctx context.Context, s Store, name, from, text string, replace bool) (Defined, error) {
	x := defineAct{Store: s.Name(), Name: name, From: from, Text: text, Replace: replace}
	if a.graph != nil {
		return a.defineHere(ctx, x)
	}
	if text == "" {
		var err error
		if x.From, err = filepath.Abs(from); err != nil {
			return Defined{}, err
		}
	}
	return requested[Defined](ctx, a, &x, io.Discard)
}

func (a *App) defineHere(ctx context.Context, x defineAct) (Defined, error) {
	s := storeNamed(x.Store)
	if s == nil {
		return Defined{}, said.Errorf("no %s", said.NounOf(x.Store))
	}
	raw := []byte(x.Text)
	if x.Text == "" {
		var err error
		if raw, err = os.ReadFile(x.From); err != nil {
			return Defined{}, err
		}
	}
	d, err := s.define(ctx, a, x.Name, x.From, raw, x.Replace)
	if err != nil {
		return d, err
	}
	return d, a.graph.loop.heldAgain(ctx)
}

func storeNamed(name string) Store {
	for _, s := range stores {
		if s.Name() == name {
			return s
		}
	}
	return nil
}

func (a *App) written(x Installation, replace, off bool) (string, error) {
	return a.writtenWith(x, replace, off, nil)
}

func (a *App) writtenWith(x Installation, replace, off bool, values map[string]string) (string, error) {
	s, name := x.Store(), x.Name()
	c := &defined{x: x, off: off, values: values}
	if replace {
		if !s.Exists(a, name) {
			return "", said.Errorf("no %s %q to update; add it instead", said.NounOf(s.Name()), name)
		}
		_, c.was, _ = a.files.Read(s.file(a, name))
	}
	staged, err := s.stage(a, x)
	if err != nil {
		return "", err
	}
	c.staged = staged
	if err := a.change(c); err != nil {
		_ = os.RemoveAll(staged)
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
