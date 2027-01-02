package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/state"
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
	n.ended.Store(nil)
	is := n.state()
	if was := n.log().Failing(); !r.Failed.IsZero() && (was == nil || was.Error != r.Failed.String()) {
		logf("stream %s: %s", stream, r.Failed)
	}
	fresh, err := r.To(&is, n.log(), g.whoTakes(stream))
	if n.held.Store(&is); len(fresh) > 0 {
		g.state.HasNews(stream, fresh)
		if !g.sequencer.StillBuilds() {
			err = errors.Join(err, g.haveTheirLines(stream, n.log()))
		}
	}
	return err
}

func (g *graph) handsOn(is state.News) {
	under := g.sequencer.WaitsUnder()
	if _, read := g.streamCalled(is.Stream); read.keepsItsLog() {
		g.saysWhoTheyWaitFor(under, is.Stream, is.Events)
	}
	g.sequencer.Takes(under, is.Events...)
}

func (g *graph) saysWhoTheyWaitFor(ctx context.Context, stream string, evs []occurrence.Observed) {
	log := g.streamLog(stream)
	unnamed := slices.DeleteFunc(slices.Clone(evs), func(ev occurrence.Observed) bool { return !log.MoreMayHear(ev.ID) })
	if len(unnamed) == 0 {
		return
	}
	if err := g.namesThem(ctx, whoTheyWaitFor{stream, unnamed}); err != nil {
		logf("stream %s: who its events wait for is looked at again in a minute, or at the next start: %v", stream, err)
		go func() {
			if sysenv.Wait(ctx, fileAgain) {
				g.saysWhoTheyWaitFor(ctx, stream, unnamed)
			}
		}()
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

func (g *graph) namesThem(ctx context.Context, are whoTheyWaitFor) (err error) {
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
			g.saysWhoTheyWaitFor(ctx, name, evs)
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
