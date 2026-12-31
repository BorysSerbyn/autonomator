package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

type streamReading struct {
	Name  string
	Read  streams.Read
	fresh []occurrence.Observed
}

func (c *streamReading) apply(g *graph) (err error) {
	of, read := g.streamCalled(c.Name)
	if of == nil {
		return nil
	}
	read.openLog(g, of, c.Name)
	if read.ended.Load() != nil {
		read.ended.Store(nil)
	}
	is := read.state()
	c.fresh, err = c.Read.To(&is, read.log(), g.whoTakes(c.Name))
	if read.held.Store(&is); len(c.fresh) > 0 && !g.loop.StillBuilds() {
		err = errors.Join(err, g.haveTheirLines(c.Name))
	}
	return err
}

func (g *graph) handsOn(ctx context.Context, stream string, evs []occurrence.Observed, again bool) {
	if _, read := g.streamCalled(stream); !read.keepsItsLog() {
		g.heard(ctx, stream, evs...)
		return
	}
	to := g.listeningOnceBuilt(ctx, stream)
	if again {
		to = slices.DeleteFunc(slices.Clone(to), (*trigger).endsInALine)
	}
	var unnamed error
	log := g.streamLog(stream)
	if some := slices.DeleteFunc(slices.Clone(evs), func(ev occurrence.Observed) bool { return !log.MoreMayHear(ev.ID) }); len(some) > 0 {
		unnamed = g.sayWhoTheyWaitFor(ctx, whoTheyWaitFor{stream, some})
	}
	errs := []error{unnamed}
	var each []mainloop.Given
	for _, ev := range evs {
		each = append(each, given(to, ev)...)
	}
	left := map[string]bool{}
	for i, err := range g.loop.GivesEach(ctx, each...)(ctx) {
		if err != nil {
			errs, left[each[i].Observed[0].ID] = append(errs, err), true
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
	for err = errNotKnownYet; errors.Is(err, errNotKnownYet) && ctx.Err() == nil && g.loop.OnceBuilt(ctx) == nil; {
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
	return errors.Join(append(errs, g.haveTheirLines(c.stream))...)
}

func (g *graph) whatEndedInALine(stream string) (ended map[string][]string, unread error) {
	log, mayBe := g.streamLog(stream), map[*automation][]occurrence.Observed{}
	ended = map[string][]string{}
	log.EachWaiting(func(ev occurrence.Observed, whoFor []string) {
		for _, name := range whoFor {
			if g.automation(name) == nil {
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

func (g *graph) haveTheirLines(stream string) error {
	log := g.streamLog(stream)
	ended, unread := g.whatEndedInALine(stream)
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

func (g *graph) haveALineOf(name string, evs []occurrence.Observed) error {
	var errs []error
	for _, ev := range evs {
		errs = append(errs, g.streamLog(ev.Stream).HasLinesOf(ev.ID, name))
	}
	return errors.Join(errs...)
}

func (g *graph) letsGoOfWhatEnded[T thing](of T, stream string, log func(T) *stateAndLog) {
	g.controller(of, does("let go of the events of "+stream+" that ended in a line").shortly("let go of what ended in a line"), func(_ context.Context, _ *App, again tryAgain) (ownChange[T], error) {
		if ended, unread := g.whatEndedInALine(stream); len(ended) == 0 && (unread != nil || !log(of).log().SomeMayBeOver()) {
			return nil, nil
		}
		return func(T) error {
			if err := g.haveTheirLines(stream); err != nil {
				again(fileAgain)
				return err
			}
			return nil
		}, nil
	}, anyThing(func(part string) bool {
		_, name, _ := strings.Cut(part, ":")
		return log(of).log().WaitsFor(name) && (isAHistory(part) || strings.HasPrefix(part, automationKey))
	}))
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
	g.eachLog(func(stream string, _ streams.Log) { errs = append(errs, g.haveTheirLines(stream)) })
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
