package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Deleted struct {
	Path string
	Text said.Text
}

func (a *App) Delete(s Store, name string) (Deleted, error) {
	return requested[Deleted](context.Background(), a, &deleteAct{Store: s.Name(), Name: name}, io.Discard)
}

type deleteAct struct{ Store, Name string }

func (a *App) deleteHere(x deleteAct) (Deleted, error) {
	o, err := a.graph.deletable(storeNamed(x.Store), x.Name)
	if err != nil {
		return Deleted{}, err
	}
	putBack, err := takeOutSecrets(a.Plugins.Secrets, secretKeysOf(o))
	if err != nil {
		return Deleted{}, fmt.Errorf("%s isn't deleted, as its secrets can't be: %w", x.Name, err)
	}
	c := &deleted{store: o.installed().store, name: x.Name}
	if err := a.change(c); err != nil {
		return Deleted{}, errors.Join(err, putBack())
	}
	if len(c.left) > 0 {
		return c.done, fmt.Errorf("deleted %s, %s", c.done.Path, strings.Join(c.left, "; "))
	}
	return c.done, nil
}

func (g *graph) deletable(s Store, name string) (UserDefined, error) {
	o := g.at(s, name)
	if o == nil {
		_, err := g.app.find(s, name)
		return nil, err
	}
	for _, why := range whyNotDeletable {
		if err := why(g, s, name); err != nil {
			return nil, err
		}
	}
	return o, nil
}

type deleted struct {
	store Store
	name  string
	done  Deleted
	left  []string
}

func (c *deleted) apply(g *graph) (effect, error) {
	a, s := g.app, c.store
	o, err := g.deletable(s, c.name)
	if err != nil {
		return effect{}, err
	}
	c.done = Deleted{Path: s.file(a.Layout, c.name), Text: s.deleted(a, o)}
	if err := s.remove(a.Layout, c.name); err != nil {
		return effect{}, err
	}
	did, err := g.forget(s, c.name)
	if err != nil {
		c.left = append(c.left, fmt.Sprintf("but not all it kept: %v", err))
	}
	took, err := g.takeIn(takenIn{Names: []string{c.name}})
	if err != nil {
		c.left = append(c.left, err.Error())
	}
	return did.and(took), nil
}

var whyNotDeletable []func(g *graph, s Store, name string) error
