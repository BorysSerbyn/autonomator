package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type streamReading struct {
	Name string
	Read streams.Read
}

func (c *streamReading) apply(g *graph) error {
	of, read := g.streamCalled(c.Name)
	if of == nil {
		return nil
	}
	return read.takes(g, of, c.Name, c.Read)
}

func (n *stateAndLog) takes(g *graph, of thing, stream string, r streams.Read) error {
	n.openLog(g, of, stream)
	if n.ended.Load() != nil {
		n.ended.Store(nil)
	}
	is := n.state()
	if was := n.log().Failing(); !r.Failed.IsZero() && (was == nil || was.Error != r.Failed.String()) {
		logf("stream %s: %s", stream, r.Failed)
	}
	fresh, err := r.To(&is, n.log(), g.whoTakes(stream))
	if n.held.Store(&is); len(fresh) == 0 {
		return err
	}
	g.state.HasNews(stream, fresh)
	if g.sequencer.StillBuilds() {
		return err
	}
	return errors.Join(err, g.haveTheirLines(stream, n.log()))
}

func (g *graph) handsOn(ctx context.Context, stream string, evs []occurrence.Observed, again bool) {
	evs = slices.Clone(evs)
	for i := range evs {
		evs[i].Stream = stream
	}
	if _, read := g.streamCalled(stream); !read.keepsItsLog() {
		g.sequencer.Takes(ctx, evs...)
		return
	}
	var unnamed error
	log := g.streamLog(stream)
	if some := slices.DeleteFunc(slices.Clone(evs), func(ev occurrence.Observed) bool { return !log.MoreMayHear(ev.ID) }); len(some) > 0 {
		unnamed = g.sayWhoTheyWaitFor(ctx, whoTheyWaitFor{stream, some})
	}
	errs := []error{unnamed}
	heard := make([]func(context.Context) error, len(evs))
	for i, ev := range evs {
		heard[i] = g.sequencer.Heard(ctx, again, ev)
	}
	left := map[string]bool{}
	for i, once := range heard {
		if err := once(ctx); err != nil {
			errs, left[evs[i].ID] = append(errs, err), true
		}
	}
	if err := errors.Join(errs...); err != nil {
		logf("stream %s: its events are handed on again in a minute, or at the next start: %v", stream, err)
		if unnamed == nil {
			evs = slices.DeleteFunc(slices.Clone(evs), func(ev occurrence.Observed) bool { return !left[ev.ID] })
		}
		go g.handsOnAgain(ctx, stream, evs)
	}
}

func (g *graph) handsOnAgain(ctx context.Context, stream string, evs []occurrence.Observed) {
	if sysenv.Wait(ctx, fileAgain) {
		g.handsOn(ctx, stream, evs, true)
	}
}

type whoTheyWaitFor struct {
	stream string
	evs    []occurrence.Observed
}

var (
	errNotKnownYet       = errors.New("who hears its events isn't known yet")
	errAutomationsUnread = errors.New("the automations can't be read, so who hears its events isn't known")
)

func (g *graph) sayWhoTheyWaitFor(ctx context.Context, are whoTheyWaitFor) (err error) {
	for err = errNotKnownYet; errors.Is(err, errNotKnownYet) && ctx.Err() == nil && g.sequencer.OnceBuilt(ctx) == nil; {
		err = g.writer.apply(&are)
	}
	return err
}

func (c *whoTheyWaitFor) apply(g *graph) error {
	if g.lacksAutomations() {
		return errAutomationsUnread
	}
	log, whoTakes := g.streamLog(c.stream), g.whoTakes(c.stream)
	var errs []error
	for _, ev := range c.evs {
		names, known := whoTakes(ev)
		if !known {
			return errNotKnownYet
		}
		errs = append(errs, log.WaitsForThese(ev.ID, names))
	}
	return errors.Join(append(errs, g.haveTheirLines(c.stream, log))...)
}

func (g *graph) whatEndedInALine(log streams.Log) (ended map[string][]string, unread error) {
	mayBe := map[*automation][]occurrence.Observed{}
	ended = map[string][]string{}
	log.EachWaiting(func(ev occurrence.Observed, whoFor []string) {
		for _, name := range whoFor {
			if n := g.automation(name); n == nil || n.history().hasALineOf(ev) {
				ended[ev.ID] = append(ended[ev.ID], name)
			}
		}
	})
	log.EachMayBeOver(func(ev occurrence.Observed, whoFor []string) {
		for _, name := range whoFor {
			if n := g.automation(name); n != nil {
				mayBe[n] = append(mayBe[n], ev)
			}
		}
	})
	for n, evs := range mayBe {
		left, err := n.withoutALine(evs)
		if err != nil {
			unread = errors.Join(unread, fmt.Errorf("the runs of %s: %w", n.name, err))
		}
		for _, ev := range evs {
			if !slices.ContainsFunc(left, ev.Is) {
				ended[ev.ID] = append(ended[ev.ID], n.name)
			}
		}
	}
	return ended, unread
}

func (g *graph) haveTheirLines(stream string, log streams.Log) error {
	ended, unread := g.whatEndedInALine(log)
	if unread == nil {
		log.NoneIsOver()
	} else {
		logf("stream %s: which of its events have a line already can't all be read: %v", stream, unread)
	}
	var errs []error
	for event, names := range ended {
		errs = append(errs, log.HasLinesOf(event, names...))
	}
	return errors.Join(errs...)
}

var whatHasALine = changeAcrossThings("what has a line")

func (g *graph) letsGoOfWhatEnded[T thing](of T, stream string, log func(T) *stateAndLog) {
	g.controller(of, does("let go of the events of "+stream+" that ended in a line").shortly("let go of what ended in a line"), func(_ context.Context, _ *App, again tryAgain) (ownChange[T], error) {
		if ended, unread := g.whatEndedInALine(log(of).log()); len(ended) == 0 && (unread != nil || !log(of).log().SomeMayBeOver()) {
			return nil, nil
		}
		return func(of T) error {
			if err := g.haveTheirLines(stream, log(of).log()); err != nil {
				again(fileAgain)
				return err
			}
			return nil
		}, nil
	}, whatHasALine)
}

type asItsLogsSay struct{}

func (asItsLogsSay) apply(g *graph) error {
	for n := range all[thing](g) {
		for _, s := range n.tendedBy().streams {
			if !s.inMemory && s.opened.Load() == nil {
				s.openLog(g, n, s.Name)
				s.close()
			}
		}
	}
	var errs []error
	g.eachLog(func(stream string, log streams.Log) { errs = append(errs, g.haveTheirLines(stream, log)) })
	return errors.Join(errs...)
}

func (g *graph) streamsToHandOn() (takeUp func(context.Context)) {
	if err := g.writer.apply(asItsLogsSay{}); err != nil {
		logf("what still waits on the streams can't all be sorted out: %v", err)
	}
	toHandOn := map[string][]occurrence.Observed{}
	g.eachLog(func(stream string, log streams.Log) {
		evs, err := log.Waiting()
		if err != nil {
			logf("stream %s: not all that waits can be read: %v", stream, err)
		}
		if len(evs) > 0 {
			toHandOn[stream] = evs
		}
	})
	return func(ctx context.Context) {
		for name, evs := range toHandOn {
			g.handsOn(ctx, name, evs, true)
		}
	}
}

func (g *graph) waitsOnAStream(name string) (since time.Time, waits bool) {
	g.eachLog(func(_ string, log streams.Log) {
		if at, does := log.NeedsLinesOf(name); does && (!waits || at.Before(since)) {
			since, waits = at, true
		}
	})
	return since, waits
}
