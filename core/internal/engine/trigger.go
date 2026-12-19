package engine

import (
	"fmt"
	"iter"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type trigger interface {
	called(action string) string
	actions(as *Actions, name string, run, dry bool)
	config(vals settings.Values, key func(string) string) (occurrence.Trigger, error)
	approval() *trust.Trigger
	problems(a *App) []problem.Problem
	dependencies(a *App) Dependencies
	replay(l occurrence.Listening, hook string, to time.Time) (iter.Seq[occurrence.Expected], bool)
	events(occ occurrence.Actual) ([]occurrence.Observed, error)
	recall(a *App, hook string, g runstatus.Gap) (occurrence.Actual, error)
	turnOn(a *App, x *Automation, rd readiness) TurnOn
	sample(a *App, name string, ev occurrence.Observed) (occurrence.Actual, error)
	writeWarning(writes []string) string
	describe(a *App, v *HookFacts, rd readiness, now time.Time)
}

type onSchedule struct{}

func (onSchedule) called(action string) string { return "a " + action }

func (onSchedule) actions(as *Actions, name string, run, dry bool) {
	if run {
		as.add("run", "", name)
	}
	if dry {
		as.add("dry-run", "", name)
	}
}

func (onSchedule) replay(l occurrence.Listening, hook string, to time.Time) (iter.Seq[occurrence.Expected], bool) {
	return l.Replay(hook, to), true
}

func (onSchedule) approval() *trust.Trigger        { return nil }
func (onSchedule) problems(*App) []problem.Problem { return nil }
func (onSchedule) dependencies(*App) Dependencies  { return nil }
func (onSchedule) writeWarning([]string) string    { return "" }

func (onSchedule) describe(_ *App, v *HookFacts, rd readiness, _ time.Time) {
	c := rd.Config
	v.Schedule = string(c.Schedule)
	if c.Schedule != "" {
		v.Staleness = settings.DurationText(c.Staleness)
	}
}

func (onSchedule) config(vals settings.Values, key func(string) string) (occurrence.Trigger, error) {
	if _, err := vals.Get(key("schedule")); err != nil {
		return occurrence.Trigger{}, nil
	}
	t := occurrence.Trigger{Schedule: occurrence.Schedule(vals.String(key("schedule")))}
	var err error
	t.Staleness, err = vals.Duration(key("staleness"))
	return t, err
}

func (onSchedule) events(occurrence.Actual) ([]occurrence.Observed, error) { return nil, nil }

func (onSchedule) recall(_ *App, hook string, g runstatus.Gap) (occurrence.Actual, error) {
	origin := occurrence.CatchUp
	if g.Origin == occurrence.Backfill {
		origin = occurrence.Backfill
	}
	return occurrence.At(hook, origin, g.At.Local()), nil
}

func (onSchedule) sample(_ *App, name string, _ occurrence.Observed) (occurrence.Actual, error) {
	return occurrence.Actual{}, said.Errorf("%s doesn't run on events: run it without one (`%s`)", name, said.Cmd("run", name))
}

func (onSchedule) turnOn(_ *App, x *Automation, rd readiness) TurnOn {
	c := rd.Config
	name := x.Name()
	return TurnOn{Resumes: c.Schedule != "" && !c.Enabled, Resume: said.T("run it on its schedule (", said.ScheduleOf(string(c.Schedule)), ")"),
		Resumed: said.T("Resumed " + name + ": it runs on its schedule")}
}

type onEvents struct {
	name   string
	on     hooks.On
	expect *hooks.Expect
	batch  bool
}

func (t *onEvents) called(action string) string { return "a " + action + " on events" }

func (t *onEvents) actions(as *Actions, name string, run, dry bool) {
	if run {
		as.add("fire", Hooks.Name(), name)
	}
	if dry {
		as.add("fire-dry-run", Hooks.Name(), name)
	}
}

func (*onEvents) replay(occurrence.Listening, string, time.Time) (iter.Seq[occurrence.Expected], bool) {
	return nil, false
}

func (t *onEvents) approval() *trust.Trigger {
	tr := &trust.Trigger{Stream: t.on.Stream, Type: t.on.Type, Batch: t.batch}
	if t.expect != nil {
		tr.Expect = &trust.Expect{Schedule: t.expect.Schedule, Grace: t.expect.Grace}
	}
	return tr
}

func (t *onEvents) describe(a *App, v *HookFacts, rd readiness, _ time.Time) {
	v.On, v.Expect, v.Batch = a.labeledOn(t.approval()), t.expect, t.batch
	if rd.broken() {
		return
	}
	v.Rate, v.Staleness = rd.Config.Rate, settings.DurationText(rd.Config.Staleness)
}

func (t *onEvents) config(vals settings.Values, key func(string) string) (occurrence.Trigger, error) {
	tr := occurrence.Trigger{Rate: vals.Int(key("rate")), Batch: t.batch}
	var err error
	if tr.Staleness, err = vals.Duration(key("staleness")); err != nil || t.expect == nil {
		return tr, err
	}
	tr.Expect, err = t.expect.Expectation()
	return tr, err
}

func (t *onEvents) events(occ occurrence.Actual) ([]occurrence.Observed, error) {
	evs := occ.Observed()
	if len(evs) == 0 {
		return nil, said.Errorf("%s runs on events, and this run has none (give it one: `%s`)", occ.Hook(), said.Cmd(Hooks.Name(), "fire", occ.Hook(), "--event", "<file>"))
	}
	return evs, nil
}

func (t *onEvents) recall(a *App, hook string, g runstatus.Gap) (occurrence.Actual, error) {
	e, err := history.Get(a.Layout.History(), g.Run)
	if err != nil {
		return occurrence.Actual{}, err
	}
	if len(e.Events) == 0 {
		return occurrence.Actual{}, fmt.Errorf("%s: its event wasn't kept", g.Occurrence)
	}
	return occurrence.Of(hook, occurrence.CatchUp, e.Events...), nil
}

func (t *onEvents) problems(a *App) []problem.Problem {
	if err := a.CheckOn(t.on); err != nil {
		found, _ := a.heardEvents(t.on.Stream)
		return []problem.Problem{{What: said.T("it listens for " + t.on.Type + ", which its stream " + t.on.Stream + " doesn't print (it declares " + declaredText(found) + ")"),
			Fix: said.T("edit on.type in its file to one of them and `", said.Cmd(Hooks.Name(), "update", t.name, "--from", "<file>"), "`"), Severity: problem.Error}}
	}
	return nil
}

func (t *onEvents) dependencies(a *App) Dependencies {
	if a.hearsBuiltIn(t.on.Stream) {
		return nil
	}
	return Dependencies{{&Stream{name: t.on.Stream}, false}}
}

func (t *onEvents) sample(a *App, name string, ev occurrence.Observed) (occurrence.Actual, error) {
	if ev.Stream == "" {
		ev.Stream = t.on.Stream
	}
	if found, err := a.heardEvents(ev.Stream); err == nil && !found.Prints(ev.Type) && !t.expects(ev.Type) {
		return occurrence.Actual{}, fmt.Errorf("the stream %s doesn't print %s events: it declares %s", ev.Stream, ev.Type, declaredText(found))
	}
	return occurrence.Of(name, occurrence.Manual, ev), nil
}

func (t *onEvents) expects(eventType string) bool {
	return t.expect != nil && eventType == occurrence.Missed
}

func (t *onEvents) turnOn(a *App, x *Automation, rd readiness) TurnOn {
	name, when := x.Name(), a.LabeledOn(t.on).String()
	return TurnOn{Resumes: !rd.Config.Enabled, Resume: said.T("turn it on (it runs when " + when + ")"), Resumed: said.T("Turned " + name + " on: it runs when " + when)}
}

func (t *onEvents) writeWarning(writes []string) string {
	if len(writes) == 0 {
		return ""
	}
	return fmt.Sprintf("it can write (%s) and acts on outside event data: an event "+
		"from %s could try to steer what it writes. Its prompt gets the data marked untrusted, but if it needn't "+
		"write, read-only tools are safer; or let a program act on it", strings.Join(writes, ", "), t.on.Stream)
}
