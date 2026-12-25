package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Deleted struct {
	Path string
	Text said.Text
}

func (c *Client) Delete(s Store, name string) (Deleted, error) {
	return requested[Deleted](context.Background(), c, &deleteAct{Store: s.Name(), Name: name}, io.Discard)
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
	if err := a.graph.loop.apply(&fileWritten{
		unless: func(g *graph) error { _, err := g.deletable(s, x.Name); return err },
		write:  func() error { return s.remove(l, x.Name) },
	}); err != nil {
		return Deleted{}, errors.Join(err, putBack())
	}
	unsettled := a.graph.settle(ctx)
	if a.graph.at(s, x.Name) != nil {
		return done, fmt.Errorf("deleted %s, but it couldn't be taken in: %w", done.Path, cmp.Or(unsettled, errors.New("it's still there")))
	}
	if err := a.change(&forgotten{o}); err != nil {
		return done, fmt.Errorf("deleted %s, but not all it kept: %w", done.Path, err)
	}
	_ = a.graph.makeWhatShouldExist(ctx)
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
