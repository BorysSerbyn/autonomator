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

func (x *automationDefinition) hears(ev occurrence.Observed) bool {
	return ev.Reaches(x.Name()) && x.On.Matches(ev.Type)
}

func (n *automation) offer(def *automationDefinition, ev occurrence.Observed, now time.Time) (dispatch.Due, bool) {
	a, name, c := n.g.app, n.name, def.Config
	occ := occurrence.Of(name, occurrence.OnEvent, ev)
	if n.stopped(def, occ) != "" {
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

func (n *automation) stopped(def *automationDefinition, occ occurrence.Actual) string {
	if occ.Origin() != occurrence.OnEvent {
		return ""
	}
	if !n.enabledBy(def) {
		return "it's paused"
	}
	if on := def.On; on != nil {
		if s, _ := n.g.keptIn(Streams, on.Stream).(*Stream); s != nil && s.paused() {
			return "paused"
		}
	}
	return ""
}

func (n *automation) admit(ctx context.Context, def *automationDefinition, d dispatch.Due) (occurrence.Actual, history.Entry, bool) {
	g, a, name := n.g, n.g.app, n.name
	if why := n.stopped(def, d.Occurrence); why != "" {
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
	occ, fresh := n.fresh(def, d.Occurrence)
	if !fresh {
		return occ, history.Entry{}, false
	}
	c := &rated{Name: name, Occurrence: occ, QueuedAt: d.QueuedAt, Rate: def.Config.Rate, At: time.Now()}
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
}

func (c *rated) apply(g *graph) (effect, error) {
	n, err := g.automationNamed(c.Name)
	if err != nil {
		return effect{}, err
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
		c.Why = reason.String()
		_, did := g.file(n, occ, history.Entry{Run: runstatus.Run{StartedAt: c.At, FinishedAt: &c.At, Outcome: runstatus.OutcomeSkipped, Reason: reason.String()}})
		return did.and(changed(n)), nil
	case c.Waiting:
		c.Why = fmt.Sprintf("dropped %s: %d runs of it are waiting already", occ.ID(), dispatch.MaxPending)
		_, did := g.file(n, occ, history.Entry{Run: droppedRun(fmt.Sprintf("not run: %d runs of it were waiting already", dispatch.MaxPending)), Counted: true})
		return did, nil
	case c.Rate > 0 && started >= c.Rate:
		c.Why = fmt.Sprintf("dropped %s: it already ran %d times in the last hour (its rate)", occ.ID(), c.Rate)
		_, did := g.file(n, occ, history.Entry{Run: droppedRun(fmt.Sprintf("not run: it already ran %d times in the last hour (its rate)", c.Rate)), Counted: true})
		return did, nil
	}
	var did effect
	c.Entry, did = g.file(n, occ, history.Entry{Run: runstatus.Run{StartedAt: c.At, QueuedAt: c.QueuedAt, Outcome: runstatus.OutcomeRunning}, Counted: true})
	return did, nil
}

func (n *automation) fresh(def *automationDefinition, occ occurrence.Actual) (occurrence.Actual, bool) {
	if len(occ.Observed()) == 0 {
		return occ, true
	}
	fresh, stale := occ.Split(time.Now(), def.Config.Staleness)
	if !stale.Empty() {
		recordMissed(n.g.app, stale, droppedRun("not run: it went stale waiting for its turn"))
	}
	if fresh.Empty() {
		logf("%s: dropped %s: it went stale waiting for its turn", n.name, occ.ID())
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

func (g *graph) file(n *automation, occ occurrence.Actual, e history.Entry) (history.Entry, effect) {
	e.Run, e.Events = forOccurrence(e.Run, occ), occ.Observed()
	filed, err := n.hook.file(e)
	if filed.FinishedAt != nil {
		err = errors.Join(err, n.gapRan(filed.Run))
	}
	return filed, g.filed(n.name, err)
}

func (a *App) SetEnabled(s Store, name string, on bool) (path string, err error) {
	c, err := asApplied(a, &turnedOn{Store: s.Name(), Name: name, On: on})
	return c.Path, err
}

type turnedOn struct {
	Store, Name string
	On          bool
	Path        string
}

func (c *turnedOn) apply(g *graph) (effect, error) {
	a := g.app
	x, err := a.find(storeNamed(c.Store), c.Name)
	if err != nil {
		return effect{}, err
	}
	c.Path = x.Path()
	wrote, err := g.configWritten(func() error { return a.setEnabled(x.Section(), x.Name(), x.Settings(), c.On) })
	if err != nil {
		return wrote, err
	}
	resumed, err := (&pausedPastRate{Name: c.Name}).apply(g)
	return wrote.and(resumed), err
}

type pausedPastRate struct {
	Name string
	Why  said.Text
}

func automationKept(g *graph, name string) []statustree.Node {
	if n := g.automation(name); n != nil {
		return []statustree.Node{n}
	}
	return nil
}

func (c *pausedPastRate) apply(g *graph) (effect, error) {
	o, err := g.owner(c.Name)
	if err != nil {
		return effect{}, err
	}
	n, ok := o.(*automation)
	if !ok {
		return effect{}, nil
	}
	var why *said.Text
	if !c.Why.IsZero() {
		why = &c.Why
	}
	n.pausedPastRate.Store(why)
	return changed(n), nil
}

func (n *automation) missed(def *automationDefinition, d dispatch.Due, late time.Duration) {
	g, name, occ := n.g, n.name, d.Occurrence
	if late <= d.Staleness {
		c := &rated{Name: name, Occurrence: occ, Rate: def.Config.Rate, Waiting: true, At: time.Now()}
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
