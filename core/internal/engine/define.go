package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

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
	x.Staged, err = s.stage(a.Layout, parsed)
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
	if o, _, err := a.graph.installationIn(s, x.Name); err == nil {
		p, pauses := o.(pausable)
		d.Enabled = !pauses || p.pausing().Load() == nil
		d.Untrusted, _ = reviewOf(o).untrusted()
	}
	return d, nil
}

func stagedFor(dir, name, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel) && strings.HasPrefix(filepath.Base(path), "."+name+"-")
}

func (a *App) written(ctx context.Context, x Installation, staged string, replace bool) error {
	s, l, name := x.Store(), a.Layout, x.Name()
	if err := a.graph.takeInNow(ctx, name); err != nil {
		return err
	}
	placed, err := s.placed(l, x, staged)
	if err != nil {
		return err
	}
	o := a.graph.at(s, name)
	if replace && o == nil {
		return said.Errorf("no %s %q to update; add it instead", said.NounOf(s.Name()), name)
	}
	if n, ok := a.graph.keptIn(s, name).(pausable); ok && !replace && s.startsPaused() {
		if err := a.change(&pausedBefore{n}); err != nil {
			return err
		}
	}
	err = a.writesFile(ctx, &fileWritten{
		unless: func(g *graph) error { return g.asItWas(s, name, replace) },
		write:  func() error { return s.write(l, placed, staged) },
	})
	if err != nil {
		return err
	}
	return a.graph.takenIn(s, name)
}

type pausedBefore struct{ n pausable }

func (c *pausedBefore) apply(*graph) (effect, error) {
	c.n.pausing().Store(&pause{})
	return changed(c.n), nil
}

func (g *graph) asItWas(s Store, name string, replacing bool) error {
	if why := g.nameTaken(name); !replacing && !why.IsZero() {
		return &said.Error{Text: why}
	}
	path := s.file(g.app.Layout, name)
	for _, other := range stores {
		there, err := other.onDisk(g.app.Layout, name)
		if err != nil {
			return err
		}
		if there != g.dataFolder().onDisk().things[other.Name()][name] {
			return said.Errorf("%s changed on disk while it was being written: try again", path)
		}
	}
	return nil
}

func (g *graph) takenIn(s Store, name string) error {
	o := g.at(s, name)
	if o == nil {
		return fmt.Errorf("%s is written, but it couldn't be taken in", s.file(g.app.Layout, name))
	}
	if o.defined() == nil {
		return fmt.Errorf("%s is written, but %w", s.file(g.app.Layout, name), o.installed().notLoading(false).Err())
	}
	return nil
}
