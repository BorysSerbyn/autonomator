package engine

import (
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type Deleted struct {
	Path string
	Text said.Text
}

func (a *App) Delete(s Store, name string) (Deleted, error) {
	c, err := asApplied(a, &deleted{Store: s.Name(), Name: name})
	if err != nil {
		return Deleted{}, err
	}
	if len(c.Left) > 0 {
		err = fmt.Errorf("deleted %s, %s", c.Done.Path, strings.Join(c.Left, "; "))
	}
	return c.Done, err
}

type deleted struct {
	Store, Name string
	Done        Deleted
	Left        []string
}

func (c *deleted) apply(g *graph) (effect, error) {
	a, s := g.app, storeNamed(c.Store)
	o := g.at(s, c.Name)
	if o == nil {
		_, err := a.find(s, c.Name)
		return effect{}, err
	}
	gone := deletion{store: s, name: c.Name, was: o.defined()}
	for _, f := range forgetters {
		if f.able == nil {
			continue
		}
		if err := f.able(g, gone); err != nil {
			return effect{}, err
		}
	}
	c.Done = Deleted{Path: s.file(a.Layout, c.Name), Text: s.deleted(a, o)}
	if err := s.remove(a.Layout, c.Name); err != nil {
		return effect{}, err
	}
	did := changed()
	for _, f := range forgetters {
		if f.forget == nil {
			continue
		}
		forgot, err := f.forget(g, gone)
		did = did.and(forgot)
		if err != nil {
			c.Left = append(c.Left, fmt.Sprintf("%s: %v", f.left, err))
		}
	}
	dropped, err := g.forget(s, c.Name)
	if err != nil {
		c.Left = append(c.Left, fmt.Sprintf("but not all it logged: %v", err))
	}
	took, err := g.takeIn(takenIn{Names: []string{c.Name}})
	if err != nil {
		c.Left = append(c.Left, err.Error())
	}
	return did.and(dropped).and(took), nil
}

type deletion struct {
	store Store
	name  string
	was   Installation
}

func (d deletion) section() string {
	if d.was != nil {
		return d.was.Section()
	}
	return d.store.section()
}

type forgetter struct {
	left   string
	able   func(g *graph, d deletion) error
	forget func(g *graph, d deletion) (effect, error)
}

var forgetters []forgetter

var (
	forgetSettings = forgetter{left: "but its settings remain", forget: func(g *graph, d deletion) (effect, error) {
		return g.configWritten(func() error {
			return (settings.Store{Path: g.app.Layout.Config()}).ResetPrefix(settingKey(d.section(), d.name, ""))
		})
	}}
	forgetSecrets = forgetter{forget: func(g *graph, d deletion) (effect, error) {
		return (&secretsDropped{Keys: d.secretKeys()}).apply(g)
	}}
	forgetOwn = forgetter{left: "but not all it kept", forget: func(g *graph, d deletion) (effect, error) {
		return d.store.forget(g, d.name)
	}}
)

func (d deletion) secretKeys() []string {
	var keys []string
	if d.was != nil {
		for _, sec := range d.was.secrets() {
			keys = append(keys, secretOf(d.was.secretPrefix(), d.name, sec).Key)
		}
	}
	return keys
}
