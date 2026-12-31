package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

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
	if some := g.waitForNoOneYet(stream, evs); len(some) > 0 {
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
	now := time.Now()
	for i := range evs {
		if evs[i].Heard.IsZero() {
			evs[i].Heard = now
		}
	}
	if sysenv.Wait(ctx, fileAgain) {
		g.handsOn(ctx, stream, evs, true)
	}
}

func (g *graph) waitForNoOneYet(stream string, evs []occurrence.Observed) (some []occurrence.Observed) {
	g.streamLog(stream).EachWaiting(func(ev occurrence.Observed, whoFor []string) {
		if len(whoFor) == 0 && slices.ContainsFunc(evs, ev.Is) {
			some = append(some, ev)
		}
	})
	return some
}

type whoTheyWaitFor struct {
	stream string
	evs    []occurrence.Observed
}

var errNotKnownYet = errors.New("who hears its events isn't known yet")

func (g *graph) sayWhoTheyWaitFor(ctx context.Context, are whoTheyWaitFor) (err error) {
	for err = errNotKnownYet; errors.Is(err, errNotKnownYet) && ctx.Err() == nil && g.loop.OnceBuilt(ctx) == nil; {
		err = g.writer.apply(&are)
	}
	return err
}

func (c *whoTheyWaitFor) apply(g *graph) error {
	log, whoTakes := g.streamLog(c.stream), g.whoTakes(c.stream)
	var errs []error
	for _, ev := range c.evs {
		names, known := whoTakes(ev)
		if !known {
			return errNotKnownYet
		}
		errs = append(errs, log.WaitsForThese(ev.ID, names))
	}
	return errors.Join(errs...)
}

type endedInALine struct {
	ev    occurrence.Observed
	names []string
}

func (g *graph) whatEndedInALine(stream string, looks func(n *automation, since time.Time, each func(*history.Entry)) error) (ended []endedInALine) {
	g.streamLog(stream).EachWaiting(func(ev occurrence.Observed, whoFor []string) {
		is := endedInALine{ev: ev}
		for _, name := range whoFor {
			if g.isOverFor(name, ev, looks) {
				is.names = append(is.names, name)
			}
		}
		if len(is.names) > 0 {
			ended = append(ended, is)
		}
	})
	return ended
}

func (g *graph) isOverFor(name string, ev occurrence.Observed, looks func(n *automation, since time.Time, each func(*history.Entry)) error) (over bool) {
	n := g.automation(name)
	if n == nil {
		return true
	}
	if err := looks(n, ev.Heard, func(e *history.Entry) { over = over || e.IsFor(ev) }); err != nil {
		logf("%s: its runs since %s can't all be read, for the events it had: %v", name, ev.Heard.Format(time.RFC3339), err)
	}
	return over
}

func haveTheirLines(log streams.Log, ended []endedInALine) error {
	var errs []error
	for _, is := range ended {
		errs = append(errs, log.HasLinesOf(is.ev.ID, is.names...))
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
		if len(g.whatEndedInALine(stream, (*automation).ranAmongTheLatest)) == 0 {
			return nil, nil
		}
		return func(of T) error {
			if err := haveTheirLines(log(of).log(), g.whatEndedInALine(stream, (*automation).ranAmongTheLatest)); err != nil {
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
	g.eachLog(func(stream string, log streams.Log) {
		errs = append(errs, haveTheirLines(log, g.whatEndedInALine(stream, (*automation).ranSince)))
	})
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

func (g *graph) eachLog(do func(stream string, log streams.Log)) {
	for n := range all[thing](g) {
		if s, is := n.(*Stream); is {
			do(s.name, s.log())
		}
		for _, s := range n.tendedBy().streams {
			if !s.inMemory {
				do(s.Name, s.log())
			}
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
