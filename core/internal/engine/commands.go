package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

type command interface {
	asks(g *graph) (askedChanges, error)
}

type askedChanges []*askedChange

func (each askedChanges) asks(*graph) (askedChanges, error) { return each, nil }

type askedChange struct {
	of      thing
	makes   func(w looper.Write) error
	settled sync.Once
	why     error
}

func askedOf[T thing](of T, change looper.Change[T]) askedChanges {
	return askedChanges{{of: of, makes: func(w looper.Write) error { return change(w, of) }}}
}

func (c *askedChange) settles(how func() error) error {
	c.settled.Do(func() { c.why = how() })
	return c.why
}

func (c *askedChange) called() string { return calledByKey(c.of.Key()) }

func changesAsAsked(of looper.Thing) {
	called := calledByKey(of.Key())
	looper.Asked(of, looper.Does("change "+called+" as it's asked to").Shortly("change as it's asked to"), func(_ context.Context, by looper.Fired) (looper.Change[looper.Thing], error) {
		return func(w looper.Write, _ looper.Thing) error {
			for _, asked := range whatsAskedFor.In(by) {
				_ = asked.change.settles(func() error { return asked.change.makes(w) })
			}
			return nil
		}, nil
	}, aChange.about(of))
}

func (g *graph) heeds(ctx context.Context, c command) (settled func(context.Context) error, err error) {
	asked, err := c.asks(g)
	if err != nil {
		return nil, err
	}
	var evs []looper.Event
	for _, change := range asked {
		evs = append(evs, whatsAskedFor.SayingOf(change.of, ask{what: aChange, change: change}))
	}
	following, over := g.Following(ctx)
	settled = aMinuteOf(over)
	enough, done := aMinuteAtMost(context.WithoutCancel(ctx))
	defer done()
	unheard := g.Heard(following, evs...)(enough)
	var refused []error
	for _, change := range asked {
		refused = append(refused, change.settles(func() error {
			return cmp.Or(unheard, fmt.Errorf("the %s isn't there any more", change.called()))
		}))
	}
	return settled, cmp.Or(errors.Join(refused...), unheard)
}

func (g *graph) does(ctx context.Context, c command) error {
	settled, err := g.heeds(ctx, c)
	if err != nil {
		return err
	}
	return settled(ctx)
}

func (a *App) change(c command) error { return a.graph.does(context.Background(), c) }
