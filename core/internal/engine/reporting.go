package engine

import (
	"context"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/stories"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (g *graph) reporter[V any](of thing, d deed, tells func(evaluating.Moved[V], []passing.Change) news, on fromOutput) {
	r := own(g, of, "", d, []fromOutput{on}, func(_ context.Context, _ *App, j dispatch.Job) (toOutside, error) {
		return toOutside{do: func(_ context.Context, tell func(news) error) (told bool, err error) {
			for _, ev := range j.Why.Observed() {
				is, there := outputIn[V](ev)
				if !there {
					continue
				}
				n := tells(is, changesSoFar(ev))
				if len(n.lines)+len(n.notices) > 0 {
					told, n.because = true, changesOf(causesOf(ev))
					n.noting = &changesTold{n.because, d.name}
				}
				if err = tell(n); err != nil {
					break
				}
			}
			return told, err
		}}, nil
	})
	due := r.due
	r.due = func(ev occurrence.Observed) (j dispatch.Job, wanted bool) {
		if !on.inForce() {
			return j, false
		}
		return due(ev)
	}
	t := of.tendedBy()
	t.reporters = append(t.reporters, r)
}

func (g *graph) toLog(is evaluating.Moved[*wholeStatus], through []passing.Change) news {
	if is.Is.grey {
		return news{}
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
	return news{lines: append(lines, stories.Of(red, since, through, func(key string) evaluating.Tree { return evaluating.TreeOf(statuses()[key]) })...)}
}

func (g *graph) statuses() map[string]evaluating.Heard {
	of := map[string]evaluating.Heard{}
	for n, e := range g.evaluated {
		if e.puts.Name() == partOf(n.Key(), TheStatus) {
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

func (g *graph) toNotify(is evaluating.Moved[*wholeStatus], _ []passing.Change) news {
	told := reporters.Told(is.Is.all.drawn().at(is.At), g.notifyTool().told())
	return news{notices: slices.DeleteFunc(told, func(n reporters.Notice) bool { return n.Red && !g.app.failureNotifications() })}
}

func (g *graph) letsFollow[V comparable, Q, Part any](what string, of thing, is *evaluating.Output[V], part func(V, Q) (Part, error)) *followed[V, Q, Part] {
	who := followedAs(func() (V, error) { return outputNow(g, is) }, part)
	g.reporter(of, does("show the "+what), toWhoFollows(who), outputOf(is))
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

func toWhoFollows[V comparable, Q, Part any](what *followed[V, Q, Part]) func(evaluating.Moved[V], []passing.Change) news {
	return func(is evaluating.Moved[V], _ []passing.Change) news {
		what.shows(is.Is)
		return news{}
	}
}

func (g *graph) toTheWatch(is evaluating.Moved[watched], _ []passing.Change) news {
	shows := &pushedStatus{watched: is.Is, at: is.At}
	if last, _ := g.watching.shown(); last != nil && last.whole == is.Is.whole {
		shows.at = last.at
	}
	g.watching.shows(shows)
	return news{}
}

func (g *graph) appEventLines(ctx context.Context, cursor string, out io.Writer) error {
	return appevents.Print(out, cursor, time.Now(), func(heard func(appevents.Heard) error) error {
		for {
			is, next := g.watching.shown()
			kept, nextKept := g.notifications.shown()
			if is != nil && kept != nil {
				own, _ := g.among(kept, notifications.Which{Whose: runstatus.Whose{Own: true}})
				if err := heard(appevents.Heard{Status: is.whole.own.drawn().at(is.at), Notifications: own.Notifications}); err != nil {
					return err
				}
			}
			select {
			case <-ctx.Done():
				return nil
			case <-next:
			case <-nextKept:
			}
		}
	})
}
