package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

func (g *graph) handsOn(ctx context.Context, stream string, evs []occurrence.Observed) {
	if _, read := g.streamCalled(stream); !read.keepsItsLog() {
		g.heard(ctx, stream, evs...)
		return
	}
	to := g.listeningOnceBuilt(ctx, stream)
	var unnamed error
	if some := g.waitForNoOneYet(stream, evs); len(some) > 0 {
		unnamed = g.writer.apply(&whoTheyWaitFor{stream, some})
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
		g.handsOn(ctx, stream, evs)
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

func (c *whoTheyWaitFor) apply(g *graph) error {
	log, whoTakes := g.streamLog(c.stream), g.whoTakes(c.stream)
	var errs []error
	for _, ev := range c.evs {
		names, known := whoTakes(ev)
		if !known {
			return errors.New("who hears its events isn't known yet")
		}
		errs = append(errs, log.WaitsForThese(ev.ID, names))
	}
	return errors.Join(errs...)
}

func (g *graph) whoTakes(stream string) streams.WhoTakes {
	list := g.subscribedTo(stream).list.Load()
	return func(ev occurrence.Observed) (names []string, known bool) {
		if list == nil || g.loop.StillBuilds() {
			return nil, false
		}
		for _, to := range given(list.to[fromTheOutside], ev) {
			if its, is := to.To.(Hook).of().(*toDoList); is && its.whose() != nil && its.whose().takes(ev) {
				names = append(names, its.name)
			}
		}
		return names, true
	}
}

func (n *automation) takes(ev occurrence.Observed) bool {
	rd, heardAt := n.assess(), ev.Heard
	if rd.off() != "" {
		return false
	}
	if heardAt.IsZero() {
		heardAt = time.Now()
	}
	what := occurrence.Of(n.name, occurrence.OnEvent, ev)
	if late, stale := what.Stale(heardAt, rd.Config.Staleness); stale && !rd.Config.StandsAlone {
		log, _ := what.MissedText(late)
		logf("%s: %s", n.name, log)
		return false
	}
	return true
}

func (n *automation) mayHear(ev occurrence.Observed) bool {
	def := n.definition.Load()
	return def == nil || def.On != nil && def.On.Stream == ev.Stream && def.On.Matches(ev.Type)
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
	if n == nil || !n.mayHear(ev) && !n.toDo().items.Holds(todo.ForEvent(ev, ev.Heard)) {
		return true
	}
	if err := looks(n, ev.Heard, func(e *history.Entry) { over = over || e.IsFor(ev) }); err != nil {
		logf("%s: its runs since %s can't all be read, for the events it had: %v", name, ev.Heard.Format(time.RFC3339), err)
	}
	return over
}

func amongTheLatest(n *automation, _ time.Time, each func(*history.Entry)) error {
	n.history().runs.EachKept(each)
	return nil
}

func (g *graph) waitsNoMore(stream string, ended []endedInALine) error {
	log := g.streamLog(stream)
	var errs []error
	for _, is := range ended {
		errs = append(errs, log.WaitsNoMore(is.ev.ID, is.names...))
	}
	return errors.Join(errs...)
}

func (g *graph) letsGoOfWhatEnded[T thing](of T, stream string) {
	g.controller(of, does("let go of the events of "+stream+" that ended in a line").shortly("let go of what ended in a line"), func(_ context.Context, _ *App, again tryAgain) (ownChange[T], error) {
		if len(g.whatEndedInALine(stream, amongTheLatest)) == 0 {
			return nil, nil
		}
		return func(T) error {
			if err := g.waitsNoMore(stream, g.whatEndedInALine(stream, amongTheLatest)); err != nil {
				again(fileAgain)
				return err
			}
			return nil
		}, nil
	}, anyThing(func(part string) bool {
		_, name, _ := strings.Cut(part, ":")
		_, waits := g.streamLog(stream).WaitsFor(name)
		return waits && (isAHistory(part) || strings.HasPrefix(part, automationKey))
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
	for _, name := range g.loggedStreams() {
		errs = append(errs, g.waitsNoMore(name, g.whatEndedInALine(name, (*automation).ranSince)))
	}
	return errors.Join(errs...)
}

func (g *graph) streamsToHandOn() (takeUp func(context.Context)) {
	if err := g.writer.apply(asItsLogsSay{}); err != nil {
		logf("what still waits on the streams can't all be sorted out: %v", err)
	}
	toHandOn := map[string][]occurrence.Observed{}
	for _, name := range g.loggedStreams() {
		evs, err := g.streamLog(name).Waiting()
		if err != nil {
			logf("stream %s: not all that waits can be read: %v", name, err)
		}
		if len(evs) > 0 {
			toHandOn[name] = evs
		}
	}
	return func(ctx context.Context) {
		for name, evs := range toHandOn {
			g.handsOn(ctx, name, evs)
		}
	}
}

func (g *graph) loggedStreams() (names []string) {
	for n := range all[thing](g) {
		if s, is := n.(*Stream); is {
			names = append(names, s.name)
		}
		for _, s := range n.tendedBy().streams {
			if !s.inMemory {
				names = append(names, s.Name)
			}
		}
	}
	return names
}

func (g *graph) waitsOnAStream(name string) (since time.Time, waits bool) {
	for _, stream := range g.loggedStreams() {
		if at, does := g.streamLog(stream).WaitsFor(name); does && (!waits || at.Before(since)) {
			since, waits = at, true
		}
	}
	return since, waits
}
