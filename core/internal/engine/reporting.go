package engine

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/stories"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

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
	lines = append(lines, stories.Of(red, since, through, func(key string) evaluating.Tree { return evaluating.TreeOf(statuses()[key].Name(), g.WhatGoesInto) })...)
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
	for e := range g.Evaluated {
		if e.Puts.Name() == looper.PartOf(e.Of.Key(), TheStatus) {
			of[e.Of.Key()] = e.Puts
		}
	}
	return of
}

func (g *graph) whatTurnedThemRed() (changes []passing.Change) {
	for e := range g.Evaluated {
		if by, _ := e.Puts.With().([]passing.Change); healthOf(e.Last()) == runstatus.HealthError {
			changes = passing.Longest(changes, by)
		}
	}
	return changes
}

func (n *notifyTool) notifiesOfTheStatus(looper.Turn) (looper.Change[*notifyTool], error) {
	is, at, known := n.g.theApp().whole.Last()
	if !known {
		return nil, nil
	}
	told := slices.DeleteFunc(reporters.Told(is.all.drawn().at(at), n.told()), func(is reporters.Notice) bool { return is.Red && !n.g.app.failureNotifications() })
	if len(told) == 0 {
		return nil, nil
	}
	return func(w looper.Write, n *notifyTool) error {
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
	who := &followed[V, Q, Part]{by: g, what: []string{what}, last: func() (V, bool) { return is.Given(nil) }, now: func() (V, error) { return g.Now(is) }, part: part}
	looper.Reporter(of, looper.Does("show the "+what), toWhoFollows[V](g, what), looper.OutputOf(is))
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

func toWhoFollows[V any](g *graph, what string) looper.Telling[V] {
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

func healthOf(is any) runstatus.Health {
	if of, has := is.(interface{ Health() runstatus.Health }); has {
		return of.Health()
	}
	return ""
}
