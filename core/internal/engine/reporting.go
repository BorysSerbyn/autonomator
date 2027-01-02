package engine

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/stories"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type telling[V any] func(is evaluating.Moved[V], soFar []passing.Change) (does func())

func (g *graph) reporter[V any](of thing, d deed, tells telling[V], on fromOutput) *Reporter {
	return own(g, of, sequencer.Reporter, d, []fromOutput{on}, func(_ context.Context, _ *App, by sequencer.Fired) (toOutside, error) {
		var each []func()
		for _, ev := range by.Events {
			if is, there := outputIn[V](ev); there {
				if does := tells(is, changesSoFar(ev)); does != nil {
					each = append(each, does)
				}
			}
		}
		if each == nil {
			return toOutside{}, nil
		}
		return doing(func(context.Context) error {
			for _, does := range each {
				does()
			}
			return nil
		}), nil
	})
}

func (g *graph) toLog(is evaluating.Moved[*wholeStatus], through []passing.Change) (does func()) {
	if is.Is.grey {
		return nil
	}
	var was *runstatus.Snapshot
	var since time.Time
	if is.Was == nil || is.Was.grey {
		through = g.whatTurnedThemRed()
	} else {
		was, since = is.Was.all.drawn().Snapshot, is.WasAt
	}
	now, statuses := is.Is.all.drawn().Snapshot, sync.OnceValue(g.statuses)
	red := reporters.WhatTurnedRed(was, now, func(key string) bool { return statuses()[key] != nil })
	lines := reporters.Logged(was, now, red)
	lines = append(lines, stories.Of(red, since, through, func(key string) evaluating.Tree { return evaluating.TreeOf(statuses()[key].Name(), g.whatEachHears) })...)
	if len(lines) == 0 {
		return nil
	}
	return func() {
		for _, line := range lines {
			logf("%s", line)
		}
	}
}

func (g *graph) statuses() map[string]evaluating.Heard {
	of := map[string]evaluating.Heard{}
	for n, e := range g.evaluated {
		if e.puts.Name() == state.PartOf(n.Key(), TheStatus) {
			of[n.Key()] = e.puts
		}
	}
	return of
}

func (g *graph) whatTurnedThemRed() (changes []passing.Change) {
	for _, e := range g.evaluated {
		if by, _ := e.puts.With().([]passing.Change); e.health() == runstatus.HealthError {
			changes = passing.Longest(changes, by)
		}
	}
	return changes
}

func notifiesOfTheStatus(_ context.Context, a *App, _ tryAgain) (ownChange[*notifyTool], error) {
	is, at, known := a.graph.theApp().whole.Last()
	if !known {
		return nil, nil
	}
	told := slices.DeleteFunc(reporters.Told(is.all.drawn().at(at), a.graph.notifyTool().told()), func(n reporters.Notice) bool { return n.Red && !a.failureNotifications() })
	if len(told) == 0 {
		return nil, nil
	}
	return func(w state.Write, n *notifyTool) error {
		for i := range told {
			told[i] = Notification{told[i]}.notified().Notice
		}
		err := n.files(w, told)
		for _, notice := range told {
			logf("notified: %s", notice.Says())
		}
		return err
	}, nil
}

func (g *graph) letsFollow[V, Q, Part any](what string, of thing, is *evaluating.Output[V], part func(V, Q) (Part, error)) *followed[V, Q, Part] {
	who := &followed[V, Q, Part]{by: g, what: []string{what}, last: func() (V, bool) { return is.Given(nil) }, now: func() (V, error) { return outputNow(g, is) }, part: part}
	g.reporter(of, does("show the "+what), toWhoFollows[V](g, what), outputOf(is))
	g.followables[what] = who
	g.ends = append(g.ends, end{what, is, is, func() (shown any) {
		if last, _, known := is.Last(); known {
			var all Q
			shown, _ = part(last, all)
		}
		return shown
	}})
	return who
}

func toWhoFollows[V any](g *graph, what string) telling[V] {
	return func(evaluating.Moved[V], []passing.Change) (does func()) { return func() { g.showsNext(what) } }
}

func (g *graph) tellsTheAppsEvents(ctx context.Context, tell func(streams.Read)) error {
	_, read := g.streamCalled(appevents.Stream.Name)
	return appevents.Tell(read.readsFrom(), time.Now(), func(heard func(appevents.Heard) error) error {
		next, noMore := g.followedBy(askWatch, askNotifications)
		defer noMore()
		for {
			is, shown := g.watching.last()
			kept, gathered := g.notifications.last()
			if shown && gathered {
				own, _ := g.among(kept, notifications.Which{Whose: runstatus.Whose{Own: true}})
				if err := heard(appevents.Heard{Status: is.whole.own.drawn().at(is.at), Notifications: own.Notifications}); err != nil {
					return err
				}
			}
			select {
			case <-ctx.Done():
				return nil
			case <-next:
			}
		}
	}, tell)
}
