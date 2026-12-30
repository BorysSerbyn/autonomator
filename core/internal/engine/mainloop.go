package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type mainLoop struct {
	g        *graph
	welcomed map[*subscribedTo]*subscribers
	told     *tellsEvaluators
	began    time.Time
}

func (l *mainLoop) newChange(by context.Context) *passing.Change {
	l.began = occurrence.Later(time.Now(), l.began.Add(1))
	return &passing.Change{Began: l.began, Because: passing.WhatCaused(by)}
}

func (g *graph) buildsItself(boot []part) *graph {
	n := &appNode{boot: boot}
	n.exists = existing.Only(n)
	g.exists = n.exists
	g.join(n)
	loop := mainLoop{g: g, welcomed: map[*subscribedTo]*subscribers{}}
	g.writer.onceWritten(loop.heardChanges)
	comes := readWhatComesWithTheApp()
	keeps := n.told.keeper.on(string(stateChanges))
	_ = g.writer.apply(&changeOf[*appNode]{n, func(n *appNode) error {
		n.told.list.Store(&subscribers{of: map[statustree.Node][]*trigger{n: keeps}, to: map[heardIn][]*trigger{{mainloop.Building, anyPart}: keeps}})
		return errors.Join(n.comesWith.holds(comes), n.desired.holds(desired.Only(n.Key()).OnceTheySay(map[string]desired.Says{n.Key(): saidBy(n)})))
	}})
	return g
}

func (g *graph) begins(ctx context.Context) (settled func(ctx context.Context) error) {
	settled, err := g.writer.applied(ctx, &changeOf[*appNode]{g.theApp(), func(n *appNode) error {
		return errors.Join(n.running.holds(true), n.started.holds(true))
	}})
	if err != nil {
		logf("the app couldn't begin: %v", err)
	}
	return settled
}

func (l *mainLoop) heardChanges(by context.Context, said []change, awaited bool) (heeded func(ctx context.Context) error) {
	evaluators := l.g.theApp().tells.Load()
	set := l.newChange(by)
	is := mainloop.Change{Parts: partsOfWhatWasSaid(said), Newcomers: l.newOn(l.g.subscribedTo(string(stateChanges))), Is: set}
	if evaluators != l.told {
		l.told, is.Evaluators = evaluators, slices.Clone(evaluators.newcomers)
	}
	for _, c := range said {
		if hear := evaluators.whoHears(c.piece); len(hear) > 0 {
			is.Evaluators, set.Of = append(is.Evaluators, hear...), append(set.Of, c.piece)
		}
	}
	if !awaited {
		l.g.loop.Changed(by, is)
		return nil
	}
	ended := l.g.loop.ChangedAndFollows(by, is)
	return func(ctx context.Context) error {
		_ = ended(ctx)
		return ctx.Err()
	}
}

func partsOfWhatWasSaid(said []change) (parts []mainloop.Part) {
	for _, c := range said {
		thing := c.thing()
		if c.piece != thing {
			parts = append(parts, mainloop.Part{Name: c.piece})
		}
		if of := (mainloop.Part{Name: thing, ToAny: c.to == anyone}); c.to != whoeverNamesIt && !slices.Contains(parts, of) {
			parts = append(parts, of)
		}
	}
	return parts
}

func (l *mainLoop) newOn(to *subscribedTo) (added []mainloop.Trigger) {
	is, was := to.list.Load(), l.welcomed[to]
	if is != was {
		l.welcomed[to] = is
		added = is.without(was)
	}
	return added
}

func (g *graph) stillBuilds(n statustree.Node) bool {
	var missing errNotMadeYet
	return g.loop.StillBuilds() || errors.As(g.needsTakenIn(n), &missing)
}
