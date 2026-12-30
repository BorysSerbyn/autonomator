package engine

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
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
		n.told.list.Store(&subscribers{of: map[statustree.Node][]*trigger{n: keeps}, to: map[string][]*trigger{anyPart: keeps}})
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

func (l *mainLoop) heardChanges(by context.Context, said []change) (heeded func(ctx context.Context) error) {
	state := l.g.subscribedTo(string(stateChanges))
	evaluators := l.g.theApp().tells.Load()
	is := l.newChange(by)
	cause := l.g.disp.NewCause(is, l.g.theApp().onceOver())
	var shows []dispatch.Job
	if evaluators != l.told {
		l.told, shows = evaluators, dueOn(evaluators.newcomers, justSubscribed, cause)
	}
	jobs := given(l.newOn(state), changed(justSubscribed))
	var things []change
	for _, c := range said {
		if set := dueOn(evaluators.whoHears(c.piece), c.piece, cause); len(set) > 0 {
			shows, is.Of = append(shows, set...), append(is.Of, c.piece)
		}
		of := change{c.thing(), c.to}
		if c != of {
			jobs = append(jobs, given(state.hearing(c.piece), changed(c.piece))...)
		}
		if c.to != whoeverNamesIt && !slices.Contains(things, of) {
			things = append(things, of)
		}
	}
	for _, c := range things {
		jobs = append(jobs, given(state.hearing(c.piece), changed(c.piece))...)
		if c.to == anyone {
			jobs = append(jobs, given(state.hearing(anyPart), changed(c.piece))...)
		}
	}
	if len(shows) > 0 {
		l.g.underWay.Begins(is, cause.IsOver)
	}
	ended := l.g.disp.AwaitingWhatFollows(by, jobs...)
	l.g.disp.Take(shows...)
	return func(ctx context.Context) error {
		_ = ended(ctx)
		return ctx.Err()
	}
}

func dueOn(hooks []Hook, part string, cause dispatch.Cause) (jobs []dispatch.Job) {
	ev := changed(part)
	ev.Data = map[string]any{theCauses: []dispatch.Cause{cause}}
	for _, h := range hooks {
		if j, due := h.comesDue(ev); due {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

func (l *mainLoop) newOn(to *subscribedTo) (added []*trigger) {
	is, was := to.list.Load(), l.welcomed[to]
	if is != was {
		l.welcomed[to] = is
		added = is.without(was)
	}
	return added
}

func (g *graph) stillBuilds(n statustree.Node) bool {
	var missing errNotMadeYet
	return g.disp.StillBuilds() || errors.As(g.needsTakenIn(n), &missing)
}
