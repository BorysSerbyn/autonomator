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
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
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

func (a *App) written(x Installation, staged string, replace, off bool) error {
	return a.writtenWith(x, staged, replace, off, nil)
}

func (a *App) writtenWith(x Installation, staged string, replace, off bool, values map[string]string) error {
	placed, err := x.Store().placed(a.Layout, x, staged)
	if err != nil {
		return err
	}
	c := &defined{x: placed, staged: staged, off: off, values: values, read: a.Layout.readFor(takenIn{Names: []string{x.Name()}}).read}
	if replace {
		o := a.graph.at(x.Store(), x.Name())
		if o == nil {
			return said.Errorf("no %s %q to update; add it instead", said.NounOf(x.Store().Name()), x.Name())
		}
		c.was = asRead(o)
	}
	return a.change(c)
}

type defined struct {
	x      Installation
	staged string
	was    any
	off    bool
	values map[string]string
	read   filesRead
}

func (c *defined) apply(g *graph) (effect, error) {
	l, s, name := g.app.Layout, c.x.Store(), c.x.Name()
	did, err := g.takeIn(takenIn{Names: []string{name}, read: c.read})
	if err == nil {
		err = c.unchanged(g)
	}
	if err != nil {
		return did, err
	}
	if err = c.setUp(l); err == nil {
		if err = s.write(l, c.x, c.staged); err != nil && c.off {
			_ = (settings.Store{Path: l.Config()}).ResetPrefix(settingKey(c.x.Section(), name, ""))
		}
	}
	is := takenIn{Config: true, Names: []string{name}}
	if there, unread := s.onDisk(l, name); err == nil && unread == nil {
		is.read = filesRead{name: {s: {onDisk: there, x: c.x}}}
	}
	took, terr := g.takeIn(is)
	if n, ok := g.at(s, name).(pausable); ok && c.off && err == nil {
		n.pausing().Store(&pause{})
		took = took.and(changed(n))
	}
	return did.and(took), errors.Join(err, terr)
}

func (c *defined) unchanged(g *graph) error {
	name := c.x.Name()
	if c.was == nil {
		if why := g.nameTaken(name); !why.IsZero() {
			return &said.Error{Text: why}
		}
		return nil
	}
	if o := g.at(c.x.Store(), name); o == nil || !same(asRead(o), c.was) {
		return said.Errorf("%s changed on disk while it was being replaced: try again", c.x.Store().file(g.app.Layout, name))
	}
	return nil
}

func (c *defined) setUp(l Layout) error {
	st := settings.Store{Path: l.Config(), Extra: c.x.Settings()}
	for k, v := range c.values {
		if _, err := st.Set(settingKey(c.x.Section(), c.x.Name(), "params."+k), v); err != nil {
			return err
		}
	}
	return nil
}
