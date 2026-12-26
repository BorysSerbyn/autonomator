package engine

import (
	"context"
	"errors"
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

func (o *CommandsOwn) Add(ctx context.Context, s Store, name, from string, replace bool) (Defined, error) {
	return o.addFrom(ctx, s, name, from, replace, io.Discard)
}

func (o *CommandsOwn) addFrom(ctx context.Context, s Store, name, from string, replace bool, log io.Writer) (Defined, error) {
	if err := o.stagingAllowed(); err != nil {
		return Defined{}, err
	}
	x := defineAct{Store: s.Name(), Name: name, From: from, Replace: replace}
	defer x.unstage()
	if err := x.readFrom(o.Layout, s); err != nil {
		return Defined{}, err
	}
	return requested[Defined](ctx, o.Client, &x, log)
}

func (a *App) define(ctx context.Context, s Store, name, from string, replace bool) (Defined, error) {
	x := defineAct{Store: s.Name(), Name: name, From: from, Replace: replace}
	defer x.unstage()
	if err := x.readFrom(a.Layout, s); err != nil {
		return Defined{}, err
	}
	return a.defineHere(ctx, x, io.Discard)
}

func (x *defineAct) unstage() { _ = os.RemoveAll(x.Staged) }

func (x *defineAct) readFrom(l Layout, s Store) error {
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
	x.Staged, err = parsed.stage(l)
	return err
}

func (a *App) defineHere(ctx context.Context, x defineAct, log io.Writer) (Defined, error) {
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
	d, err := parsed.define(ctx, a, x.Staged, x.Replace, log)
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

func (a *App) written(ctx context.Context, x Installation, staged string, replace bool) (placed Installation, err error) {
	s, l, name := x.Store(), a.Layout, x.Name()
	_ = a.graph.settle(ctx)
	if placed, err = x.placed(l, staged); err != nil {
		return nil, err
	}
	if replace && a.graph.at(s, name) == nil {
		return nil, said.Errorf("no %s %q to update; add it instead", said.NounOf(s.Name()), name)
	}
	return placed, a.writesItsFile(ctx, s, name, replace, func() error { return placed.write(l, staged) })
}

func (a *App) writesItsFile(ctx context.Context, s fileStore, name string, replace bool, write func() error) error {
	return a.writesFile(ctx, &fileWritten{
		unless: func(g *graph) error { return g.asItWas(s, name, replace) },
		write:  write,
		of: func(g *graph) hasAFile {
			if o := g.keptIn(s, name); o != nil {
				return o
			}
			return nil
		},
		taken: func(g *graph) error { return g.takenIn(s, name) },
	})
}

func (g *graph) asItWas(s fileStore, name string, replacing bool) error {
	if why := g.nameTaken(s, name); !replacing && !why.IsZero() {
		return &said.Error{Text: why}
	}
	path := s.file(g.app.Layout, name)
	for _, other := range namesakes(s) {
		there, err := other.onDisk(g.app.Layout)(name)
		if err != nil && other == s {
			return err
		}
		if err == nil && there != g.dataFolder().onDisk().things[other.key(name)] {
			return said.Errorf("%s changed on disk while it was being written: try again", path)
		}
	}
	return nil
}

func (g *graph) nameTaken(s fileStore, name string) said.Text {
	having := g.dataFolder().storesHaving(s, name)
	if len(having) == 0 {
		return said.Text{}
	}
	section := having[0].section()
	if o := g.fromFileAt(having[0], name); o != nil && o.says() != nil {
		section = o.says().Section()
	}
	return said.F("a %s named %q already exists", said.NounOf(section), name)
}

func (g *graph) takenIn(s fileStore, name string) error {
	o := g.fromFileAt(s, name)
	if o != nil && o.says() == nil {
		return o.fromFile().notLoading(false).Err()
	}
	if o != nil {
		if _, there := o.untaken(); !there {
			return nil
		}
	}
	return errors.New("it couldn't be taken in")
}
