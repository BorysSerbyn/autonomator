package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const LoopFactor = 3

const awakePoll = 15 * time.Second

func (r *automationAction) hears(ev occurrence.Observed) bool {
	return ev.Reaches(r.d.Name()) && r.d.On.Matches(ev.Type)
}

func (r *automationAction) offer(a *App, ev occurrence.Observed, now time.Time) (dispatch.Due, bool) {
	name, c := r.d.Name(), r.c
	occ := occurrence.Of(name, occurrence.OnEvent, ev)
	if r.paused(a, occ) != "" {
		return dispatch.Due{}, false
	}
	if late, stale := occ.Stale(now, c.Staleness); stale {
		why := fmt.Sprintf("it happened %s ago, past its staleness (%s)", late.Round(time.Second), settings.DurationText(c.Staleness))
		logf("%s: dropped %s event %s: %s", name, ev.Type, ev.ID, why)
		if c.StandsAlone {
			recordMissed(a, occ, droppedRun("not run: "+why))
		}
		return dispatch.Due{}, false
	}
	return dueOf(c, occ), true
}

func (r *automationAction) paused(a *App, occ occurrence.Actual) string {
	if occ.Origin() != occurrence.OnEvent {
		return ""
	}
	if !r.c.Enabled || r.n.pausedPastRate.Load() != nil {
		return "it's paused"
	}
	if on := r.d.On; on != nil {
		if s, _ := known(a.graph, newStream(on.Stream)); s.Held() {
			return "paused"
		}
	}
	return ""
}

func (r *automationAction) admit(ctx context.Context, g *graph, d dispatch.Due) (occurrence.Actual, history.Entry, bool) {
	a, name := g.app, r.d.Name()
	if why := r.paused(a, d.Occurrence); why != "" {
		logf("%s: dropped %s: %s", name, d.Occurrence.ID(), why)
		if d.QueuedAt != nil {
			recordRun(a, d.Occurrence, stoppedWaiting(d.QueuedAt, "not run: "+why+" while it waited for its turn"))
		}
		return d.Occurrence, history.Entry{}, false
	}
	if ctx.Err() != nil {
		logf("%s: %s %s", name, notStartedReason, d.Occurrence.ForText())
		recordMissed(a, d.Occurrence, droppedRun(notStartedReason))
		return d.Occurrence, history.Entry{}, false
	}
	if !untilFullyAwake(ctx, name) || !a.untilSettled(ctx, name) {
		err := errors.New("interrupted before it started (the daemon stopped while waiting for the computer to wake fully)")
		logf("%s: %v", name, err)
		run := runOutcome(d.Occurrence.At(), time.Now(), err)
		run.QueuedAt = d.QueuedAt
		recordRun(a, d.Occurrence, run)
		return d.Occurrence, history.Entry{}, false
	}
	occ, fresh := r.fresh(a, d.Occurrence)
	if !fresh {
		return occ, history.Entry{}, false
	}
	c := &rated{Name: name, Occurrence: occ, QueuedAt: d.QueuedAt, Rate: r.c.Rate, At: time.Now()}
	if err := g.loop.apply(c); err != nil {
		logf("%s: not run %s: %v", name, d.Occurrence.ForText(), err)
		return d.Occurrence, history.Entry{}, false
	}
	if c.Why != "" {
		logf("%s: %s", name, c.Why)
	}
	return c.Occurrence, c.Entry, c.Entry.ID != ""
}

type rated struct {
	Name       string
	Occurrence occurrence.Actual
	QueuedAt   *time.Time
	Rate       int
	Waiting    bool
	At         time.Time
	Entry      history.Entry
	Why        string
	paused     bool
	filing
}

func (c *rated) changed(g *graph) []statustree.Node {
	out := c.filing.changed(g)
	if c.paused {
		out = append(out, automationKept(g, c.Name)...)
	}
	return out
}

func (c *rated) apply(g *graph) error {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return err
	}
	occ := c.Occurrence
	attempts, started := n.counted(c.At)
	switch {
	case c.Rate > 0 && attempts+1 > LoopFactor*c.Rate:
		why := said.F("it was due to run %d times in the last hour, more than %d times its rate (%d an hour)", attempts+1, LoopFactor, c.Rate)
		if !c.Waiting {
			why = said.T(why, "; its action may be setting it off again (a loop)")
		}
		reason := said.T("paused: ", why, ". Resume it with `", said.Cmd(Hooks.Name(), "resume", c.Name), "`")
		n.pausedPastRate.Store(&why)
		c.paused = true
		c.file(g, n, occ, history.Entry{Run: runstatus.Run{StartedAt: c.At, FinishedAt: &c.At, Outcome: runstatus.OutcomeSkipped, Reason: reason.String()}})
		c.Why = reason.String()
	case c.Waiting:
		c.Why = fmt.Sprintf("dropped %s: %d runs of it are waiting already", occ.ID(), dispatch.MaxPending)
		c.file(g, n, occ, history.Entry{Run: droppedRun(fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)), Counted: true})
	case c.Rate > 0 && started >= c.Rate:
		c.Why = fmt.Sprintf("dropped %s: it already ran %d times in the last hour (its rate)", occ.ID(), c.Rate)
		c.file(g, n, occ, history.Entry{Run: droppedRun(fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate)), Counted: true})
	default:
		c.Entry = c.file(g, n, occ, history.Entry{Run: runstatus.Run{StartedAt: c.At, QueuedAt: c.QueuedAt, Outcome: runstatus.OutcomeRunning}, Counted: true})
	}
	return nil
}

func (r *automationAction) fresh(a *App, occ occurrence.Actual) (occurrence.Actual, bool) {
	if len(occ.Observed()) == 0 {
		return occ, true
	}
	fresh, stale := occ.Split(time.Now(), r.c.Staleness)
	if !stale.Empty() {
		recordMissed(a, stale, droppedRun("not run: it went stale waiting for its turn"))
	}
	if fresh.Empty() {
		logf("%s: dropped %s: it went stale waiting for its turn", r.d.Name(), occ.ID())
		return occ, false
	}
	return fresh, true
}

func (n *automation) counted(now time.Time) (attempts, started int) {
	for _, e := range n.hook.runs.Kept() {
		if e.Counted && now.Sub(e.StartedAt) < rateWindow {
			attempts++
			if e.Outcome.Started() {
				started++
			}
		}
	}
	return attempts, started
}

func (f *filing) file(g *graph, n *automation, occ occurrence.Actual, e history.Entry) history.Entry {
	e.Run, e.Events = forOccurrence(e.Run, occ), occ.Observed()
	filed, err := n.hook.file(e)
	if filed.FinishedAt != nil {
		err = errors.Join(err, n.gapRan(filed.Run))
	}
	f.filed(g, n.name, err)
	return filed
}

func (a *App) SetEnabled(x Installation, on bool) error {
	return a.change(&turnedOn{Name: x.Name(), On: on})
}

type turnedOn struct {
	configChange
	Name string
	On   bool
}

func (c *turnedOn) changed(g *graph) []statustree.Node {
	return append(c.configChange.changed(g), automationKept(g, c.Name)...)
}

func (c *turnedOn) apply(g *graph) error {
	a := g.app
	x, err := a.findInstallation(c.Name)
	if err != nil {
		return err
	}
	if err := a.configWritten(func() error { return a.setEnabled(x.Section(), x.Name(), x.Settings(), c.On) }); err != nil {
		return err
	}
	return (&pausedPastRate{Name: c.Name}).apply(g)
}

type pausedPastRate struct {
	Name string
	Why  said.Text
}

func (c *pausedPastRate) changed(g *graph) []statustree.Node { return automationKept(g, c.Name) }

func automationKept(g *graph, name string) []statustree.Node {
	if n, ok := known(g, &automation{Installed: Installed{store: Hooks, name: name}}); ok {
		return []statustree.Node{n}
	}
	return nil
}

func (c *pausedPastRate) apply(g *graph) error {
	o, err := g.owner(c.Name)
	if err != nil {
		return err
	}
	n, ok := o.(*automation)
	if !ok {
		return nil
	}
	var why *said.Text
	if !c.Why.IsZero() {
		why = &c.Why
	}
	n.pausedPastRate.Store(why)
	return nil
}

func (r *automationAction) Missed(g *graph, d dispatch.Due, late time.Duration) {
	name, occ := r.d.Name(), d.Occurrence
	if late <= d.Staleness {
		c := &rated{Name: name, Occurrence: occ, Rate: r.c.Rate, Waiting: true, At: time.Now()}
		if err := g.loop.apply(c); err != nil {
			logf("%s: %v", name, err)
		}
		logf("%s: %s", name, c.Why)
		return
	}
	log, reason := occ.MissedText(late)
	logf("%s: %s", name, log)
	recordMissed(g.app, occ, runstatus.Run{StartedAt: occ.At(), Outcome: runstatus.OutcomeMissed, Reason: reason})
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

func recordMissed(a *App, occ occurrence.Actual, run runstatus.Run) {
	runs, err := a.runsOf(occ.Hook())
	var since []history.Entry
	if err == nil {
		since, err = runs.From(occ.At())
	}
	if err != nil || slices.ContainsFunc(since, func(e history.Entry) bool { return e.Occurrence == occ.Key() }) {
		return
	}
	recordRun(a, occ, run)
}

func dueOf(c RunConfig, occ occurrence.Actual) dispatch.Due {
	return dispatch.Due{Occurrence: occ, Staleness: c.Staleness, Parallel: !c.Queued, Batch: c.Batch}
}
