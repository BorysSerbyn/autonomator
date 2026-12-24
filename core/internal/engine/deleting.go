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

func (a *App) deleteHere(ctx context.Context, x deleteAct) (Deleted, error) {
	o, err := a.graph.deletable(storeNamed(x.Store), x.Name)
	if err != nil {
		return Deleted{}, err
	}
	putBack, err := takeOutSecrets(a.Plugins.Secrets, secretKeysOf(o))
	if err != nil {
		return Deleted{}, fmt.Errorf("%s isn't deleted, as its secrets can't be: %w", x.Name, err)
	}
	s, l := o.installed().store, a.Layout
	done := Deleted{Path: s.file(l, x.Name), Text: s.deleted(a, o)}
	c := &fileWritten{
		unless: func(g *graph) error { _, err := g.deletable(s, x.Name); return err },
		write:  func() error { return s.remove(l, x.Name) },
	}
	if err := a.graph.loop.apply(c); err != nil {
		return Deleted{}, errors.Join(err, putBack())
	}
	var left []string
	if err := a.graph.settle(ctx); err != nil {
		left = append(left, err.Error())
	}
	if err := a.change(&forgotten{o}); err != nil {
		left = append(left, fmt.Sprintf("but not all it kept: %v", err))
	}
	if err := a.graph.settle(ctx); err != nil && len(left) == 0 {
		left = append(left, err.Error())
	}
	if len(left) > 0 {
		return done, fmt.Errorf("deleted %s, %s", done.Path, strings.Join(left, "; "))
	}
	return done, nil
}

type forgotten struct{ of UserDefined }

func (c *forgotten) apply(g *graph) (effect, error) {
	var waited []string
	if asker, asks := c.of.(keepsWaitingNotices); asks {
		waited = asker.waitingNotices().ids()
	}
	held, err := holdNothing(c.of)
	if !held {
		return effect{}, err
	}
	g.mu.Lock()
	delete(g.things, c.of.Key())
	g.mu.Unlock()
	return changed(c.of), errors.Join(err, g.notifyTool().notices().Drop(waited...))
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

var whyNotDeletable []func(g *graph, s Store, name string) error
