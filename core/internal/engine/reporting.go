package engine

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func (g *graph) reporter[V any](of *appNode, d deed, tells func(evaluating.Moved[V]) news, on fromOutput) {
	r := own(g, of, "", d, []fromOutput{on}, func(_ context.Context, _ *App, j dispatch.Job) (toOutside, error) {
		return toOutside{do: func(_ context.Context, tell func(news) error) (told bool, err error) {
			for _, is := range outputsIn[V](j) {
				if n := tells(is); len(n.lines)+len(n.notices) > 0 {
					if told, err = true, tell(n); err != nil {
						break
					}
					g.writer.betweenChanges(func() { g.onTheirWay.reached(d.name, is.At) })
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
	of.reporters = append(of.reporters, r)
}

func toLog(is evaluating.Moved[*wholeStatus]) news {
	if is.Was == nil || is.Was.grey {
		return news{}
	}
	return news{lines: reporters.Logged(is.Was.all.drawn().Snapshot, is.Is.all.drawn().Snapshot)}
}

func (g *graph) toNotify(is evaluating.Moved[*wholeStatus]) news {
	told := reporters.Told(is.Is.all.drawn().at(is.At), g.notifyTool().told())
	return news{notices: slices.DeleteFunc(told, func(n reporters.Notice) bool { return n.Red && !g.app.failureNotifications() })}
}

func (g *graph) toTheWatch(is evaluating.Moved[watched]) news {
	g.watching.shows(is.Is, is.At)
	return news{}
}

func (g *graph) appEventLines(ctx context.Context, cursor string, out io.Writer) error {
	return appevents.Print(out, cursor, time.Now(), func(heard func(appevents.Heard) error) error {
		for {
			is, next := g.watching.shown()
			changed := g.writer.changes()
			if is != nil {
				if err := heard(appevents.Heard{Status: is.whole.own.drawn().at(is.at), Notifications: announced(g.notifyTool().notices().Kept())}); err != nil {
					return err
				}
			}
			select {
			case <-ctx.Done():
				return nil
			case <-next:
			case <-changed:
			}
		}
	})
}
