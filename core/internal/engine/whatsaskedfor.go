package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const whatsAskedFor = "what's asked for"

const (
	aRun     = "run"
	aCatchUp = "catch up"
	theAsk   = "ask"
	theGap   = "gap"
)

func asking(kind, id, hook string, at time.Time, what string, is any) occurrence.Observed {
	return occurrence.Observed{ID: id, Type: kind, At: at, Stream: whatsAskedFor, To: hook, Data: map[string]any{what: is}}
}

func (g *graph) asks(ctx context.Context, ask *runAsk) {
	now, name := time.Now(), ask.occ.Hook()
	if g.heard(ctx, whatsAskedFor, asking(aRun, now.Format(time.RFC3339Nano), name, now, theAsk, ask)) == 0 {
		ask.answer(nil, errNotInstalled(name))
	}
}

func (n *automation) asked(ev occurrence.Observed) occurrence.Actual {
	if gap, is := ev.Data[theGap].(runstatus.Gap); is {
		return occurrence.Of(n.name, catchingUpOn(gap), ev)
	}
	return occurrence.Of(n.name, occurrence.Manual, ev)
}

func catchingUpOn(gap runstatus.Gap) string {
	if gap.Origin == occurrence.Backfill {
		return occurrence.Backfill
	}
	return occurrence.CatchUp
}

func what[V any](j dispatch.Job, name string) (is V) {
	for _, ev := range j.Why.Observed() {
		if ev.Stream == whatsAskedFor {
			is, _ = ev.Data[name].(V)
		}
	}
	return is
}

func askedBy(j dispatch.Job) *runAsk { return what[*runAsk](j, theAsk) }

func whatFor(j dispatch.Job) occurrence.Actual {
	if ask := askedBy(j); ask != nil {
		return ask.occ
	}
	return j.Why
}

func errNotInstalled(name string) error { return fmt.Errorf("%s isn't installed", name) }

func (g *graph) notThere(j dispatch.Job) {
	if g.automation(j.Hook()) == nil && !j.Why.CatchesUp() && !j.Why.Empty() {
		logf("%s: not run %s: it's no longer installed", j.Hook(), whatFor(j).ForText())
		_ = notRun(g.app, j, errNotInstalled(j.Hook()))
	}
}

func (g *graph) tooMany(j dispatch.Job) {
	if ask := askedBy(j); ask != nil {
		ask.answer(nil, fmt.Errorf("not run: %d runs of %s are waiting already", dispatch.MaxPending, j.Hook()))
	} else if n := g.automation(j.Hook()); n != nil && n.runnable() != nil {
		n.hasTooMany(n.runnable(), j.Why)
	}
}

func (g *graph) queued(j dispatch.Job) {
	occ, ask := whatFor(j), askedBy(j)
	if n := g.automation(j.Hook()); n != nil && n.ranAlready(occ) {
		return
	}
	logf("%s: queued behind another run %s", j.Hook(), occ.ForText())
	ask.begin()
	if ask.shows(occ) {
		run := runstatus.Run{StartedAt: *j.QueuedAt, QueuedAt: j.QueuedAt, Outcome: runstatus.OutcomeQueued}
		writeStatus(g.app, j.Hook(), entryFor(occ, run))
	}
}

func (g *graph) drop(name, why string) int {
	dropped := g.disp.Drop(name)
	for _, j := range dropped {
		_ = notRun(g.app, j, errors.New(why))
	}
	return len(dropped)
}
