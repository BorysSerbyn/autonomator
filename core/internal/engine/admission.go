package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const LoopFactor = 3

const rateWindow = time.Hour

const (
	WakeSettle = 15 * time.Second
	awakePoll  = 15 * time.Second
)

func (r *automationAction) offer(a *App, ev occurrence.Observed, now time.Time) (dispatch.Due, bool) {
	name, c := r.x.Name(), r.c
	occ := occurrence.Of(name, occurrence.OnEvent, ev)
	if !r.x.On().Matches(ev.Type) || r.paused(a, occ) != "" {
		return dispatch.Due{}, false
	}
	if late, stale := occ.Stale(now, c.Staleness); stale {
		why := fmt.Sprintf("it happened %s ago, past its staleness (%s)", late.Round(time.Second), settings.DurationText(c.Staleness))
		logf("%s: dropped %s event %s: %s", name, ev.Type, ev.ID, why)
		if c.StandsAlone {
			recordMissed(a, r.x, occ, droppedRun("not run: "+why))
		}
		return dispatch.Due{}, false
	}
	return dueOf(c, occ), true
}

func (r *automationAction) paused(a *App, occ occurrence.Actual) string {
	if occ.Origin() != occurrence.OnEvent {
		return ""
	}
	if on, err := a.Enabled(r.x); err == nil && !on {
		return "it's paused"
	}
	return r.x.trigger.stream().paused(a)
}

func (r *automationAction) admit(ctx context.Context, a *App, d dispatch.Due) (occurrence.Actual, bool) {
	x, name := r.x, r.x.Name()
	if why := r.paused(a, d.Occurrence); why != "" {
		logf("%s: dropped %s: %s", name, d.Occurrence.ID(), why)
		if d.QueuedAt != nil {
			recordRun(a, x, d.Occurrence, stoppedWaiting(d.QueuedAt, "not run: "+why+" while it waited for its turn"), nil)
		}
		return d.Occurrence, false
	}
	if ctx.Err() != nil {
		logf("%s: %s %s", name, notStartedReason, d.Occurrence.ForText())
		recordMissed(a, x, d.Occurrence, droppedRun(notStartedReason))
		return d.Occurrence, false
	}
	occ, ok := r.rated(a, d.Occurrence)
	if !ok {
		return occ, false
	}
	if !untilFullyAwake(ctx, name) || !a.untilSettled(ctx, name) {
		err := errors.New("interrupted before it started (the daemon stopped while waiting for the computer to wake fully)")
		logf("%s: %v", name, err)
		run := runOutcome(d.Occurrence.At(), time.Now(), nil, err)
		run.QueuedAt = d.QueuedAt
		recordRun(a, x, d.Occurrence, run, nil)
		return occ, false
	}
	return occ, true
}

func (r *automationAction) limiter(a *App) *dispatch.Limiter {
	r.n.limit.CompareAndSwap(nil, &dispatch.Limiter{Window: rateWindow, Factor: LoopFactor, Started: a.startedSince})
	return r.n.limit.Load()
}

func (r *automationAction) rated(a *App, occ occurrence.Actual) (occurrence.Actual, bool) {
	x, c, name := r.x, r.c, r.x.Name()
	if len(occ.Observed()) > 0 {
		fresh, stale := occ.Split(time.Now(), c.Staleness)
		if !stale.Empty() {
			recordMissed(a, x, stale, droppedRun("not run: it went stale waiting for its turn"))
		}
		if fresh.Empty() {
			logf("%s: dropped %s: it went stale waiting for its turn", name, occ.ID())
			return occ, false
		}
		occ = fresh
	}
	switch adm, n := r.limiter(a).Admit(name, c.Rate, time.Now()); adm {
	case dispatch.OverRate:
		logf("%s: dropped %s: it already ran %d times in the last hour (its rate)", name, occ.ID(), c.Rate)
		recordMissed(a, x, occ, droppedRun(fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate)))
		return occ, false
	case dispatch.Pause:
		r.pause(a, occ, n, true)
		return occ, false
	}
	return occ, true
}

func (r *automationAction) pause(a *App, occ occurrence.Actual, n int, loop bool) {
	x, rate, name := r.x, r.c.Rate, r.x.Name()
	cause := ""
	if loop {
		cause = "; its action may be setting it off again (a loop)"
	}
	why := said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)%s", n, LoopFactor, rate, cause)
	reason := said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", name), "`")
	logf("%s: %s", name, reason)
	if err := a.setEnabled(x.Section(), name, x.Settings(), false); err != nil {
		logf("%s: couldn't pause it: %v", name, err)
	}
	if err := a.change(&pausedPastRate{Name: name, Why: why}); err != nil {
		logf("%s: couldn't keep why it was paused: %v", name, err)
	}
	if a.passNow != nil {
		a.passNow()
	}
	now := time.Now()
	recordRun(a, x, occ, runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSkipped, Reason: reason.String()}, nil)
}

func (a *App) SetEnabled(x Installation, on bool) error {
	if err := a.setEnabled(x.Section(), x.Name(), x.Settings(), on); err != nil {
		return err
	}
	if err := a.change(&pausedPastRate{Name: x.Name()}); !errors.Is(err, errDaemonDown) {
		return err
	}
	return nil
}

type pausedPastRate struct {
	Name string
	Why  said.Text
}

func (c *pausedPastRate) Apply(g *graph) error {
	o, err := g.owner(c.Name)
	if err != nil {
		return err
	}
	var why *said.Text
	if !c.Why.IsZero() {
		why = &c.Why
	}
	o.own().pausedPastRate.Store(why)
	return nil
}

func (r *automationAction) Missed(a *App, d dispatch.Due, late time.Duration) {
	x, name, occ := r.x, r.x.Name(), d.Occurrence
	if late <= d.Staleness {
		logf("%s: dropped %s: %d runs of it are waiting already", name, occ.ID(), dispatch.MaxPending)
		recordMissed(a, x, occ, droppedRun(fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)))
		if adm, n := r.limiter(a).Admit(name, r.c.Rate, time.Now()); adm == dispatch.Pause {
			r.pause(a, occ, n, false)
		}
		return
	}
	log, reason := occ.MissedText(late)
	logf("%s: %s", name, log)
	recordMissed(a, x, occ, runstatus.Run{StartedAt: occ.At(), Outcome: runstatus.OutcomeMissed, Reason: reason})
}

func (a *App) startedSince(name string, since time.Time) []time.Time {
	var at []time.Time
	_ = history.Scan(a.Layout.History(), name, since, func(b history.Brief) {
		if b.Outcome.Started() {
			at = append(at, b.StartedAt)
		}
	})
	return at
}

func untilFullyAwake(ctx context.Context, name string) bool {
	if sysenv.FullyAwake() {
		return true
	}
	logf("%s: waiting for the computer to wake fully (it's in a maintenance wake)", name)
	for !sysenv.FullyAwake() {
		if !sysenv.Wait(ctx, awakePoll) {
			return false
		}
	}
	return sysenv.Wait(ctx, WakeSettle)
}

func droppedRun(reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeMissed, Reason: reason}
}

func stoppedWaiting(queuedAt *time.Time, reason string) runstatus.Run {
	now := time.Now()
	return runstatus.Run{StartedAt: now, FinishedAt: &now, QueuedAt: queuedAt, Outcome: runstatus.OutcomeStopped, Reason: reason}
}

func recordMissed(a *App, x *Automation, occ occurrence.Actual, run runstatus.Run) {
	if n, err := a.held().automationNamed(occ.Hook()); err != nil || n.recorded(occ.Key()) {
		return
	}
	if done, err := history.Recorded(a.Layout.History(), occ.Hook(), occ.Key(), occ.At().Add(-history.Day)); err != nil || done {
		return
	}
	recordRun(a, x, occ, run, nil)
}

func dueOf(c RunConfig, occ occurrence.Actual) dispatch.Due {
	return dispatch.Due{Occurrence: occ, Staleness: c.Staleness, Parallel: !c.Queued, Batch: c.Batch}
}

type wokeUp struct{ At time.Time }

func (c *wokeUp) Apply(g *graph) error {
	g.top().woke.Store(&c.At)
	return nil
}

func (a *App) untilSettled(ctx context.Context, name string) bool {
	st := a.kept()
	if st == nil {
		return true
	}
	woke := st.g.top().woke.Load()
	if woke == nil {
		return true
	}
	left := time.Until(woke.Add(WakeSettle))
	if left <= 0 {
		return true
	}
	logf("%s: waiting %s for the network, as the computer just woke", name, left.Round(time.Second))
	return sysenv.Wait(ctx, left)
}
