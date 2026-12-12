package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type trigger interface {
	noun() string
	actions(as *Actions, name string)
	config(vals settings.Values, key func(string) string) (occurrence.Trigger, error)
	approval() *trust.Trigger
	problems(a *App) (stopping, failing []problem.Problem)
	dependencies() Dependencies
	stream() eventStream
	events(occ occurrence.Actual) ([]occurrence.Observed, error)
	recall(a *App, hook string, g runstatus.Gap) (occurrence.Actual, error)
	standing(a *App, x *Hook, rd Readiness, now time.Time) standing
	turnOn(a *App, x *Hook, rd Readiness) turnOnPlan
	sample(a *App, name string, ev occurrence.Observed) (occurrence.Actual, error)
	writeWarning(writes []string) string
	rateLimited() bool
	describe(a *App, v *HookView, rd Readiness, now time.Time)
}

type standing struct {
	entry   runstatus.Routine
	onClock bool
	on      bool
	hears   *hooks.On
}

type turnOnPlan struct {
	resumes   bool
	ask, done string
	step      *turnOnStep
}

type turnOnStep struct {
	done, optional bool
	status, ask    string
	commands       []string
}

type onSchedule struct{}

func (onSchedule) noun() string { return "routine" }

func (onSchedule) actions(as *Actions, name string) {
	as.add("run", "start", name)
	as.add("dry-run", "start", name, "--dry-run")
}

func (onSchedule) stream() eventStream                                 { return theClock{} }
func (onSchedule) approval() *trust.Trigger                            { return nil }
func (onSchedule) problems(*App) (stopping, failing []problem.Problem) { return nil, nil }
func (onSchedule) dependencies() Dependencies                          { return nil }
func (onSchedule) writeWarning([]string) string                        { return "" }
func (onSchedule) rateLimited() bool                                   { return false }

func (onSchedule) describe(_ *App, v *HookView, rd Readiness, now time.Time) {
	c := rd.Config
	v.Schedule, v.Next = string(c.Schedule), c.Next(v.Name, now)
	if c.Schedule != "" {
		v.Staleness, v.ScheduleText = settings.DurationText(c.Staleness), schedule.Text(string(c.Schedule))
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
	return occurrence.Actual{}, fmt.Errorf("%s runs on its schedule, not on events: run it with `%s run %s`", name, product.Command, name)
}

func (onSchedule) standing(_ *App, x *Hook, rd Readiness, now time.Time) standing {
	c, why := rd.Config, scheduleProblem(rd)
	if why != "" && !rd.runs() {
		waiting := rd.onlyTrust()
		return standing{entry: runstatus.Routine{Enabled: true, Problem: why, TurnOn: waiting}, onClock: waiting}
	}
	return standing{entry: runstatus.Routine{Enabled: c.Enabled, NextRunAt: c.Next(x.Name(), now), Problem: why}, onClock: true, on: c.Enabled}
}

func scheduleProblem(rd Readiness) string {
	c := rd.Config
	switch {
	case rd.ConfigErr != nil:
		return rd.ConfigErr.Error()
	case c.Schedule == "":
		return ""
	case c.Schedule.Check() != nil:
		return c.Schedule.Check().Error()
	case !c.Enabled:
		return ""
	}
	var why []string
	for _, p := range rd.All() {
		why = append(why, p.Text())
	}
	return strings.Join(why, "; ")
}

func (onSchedule) turnOn(_ *App, x *Hook, rd Readiness) turnOnPlan {
	c := rd.Config
	name, words := x.Name(), schedule.Text(string(c.Schedule))
	paused := c.Schedule != "" && !c.Enabled
	t := turnOnPlan{resumes: paused, ask: "run it on its schedule (" + words + ")", done: "Resumed " + name + ": it runs on its schedule"}
	trusted := rd.trusted()
	st := &turnOnStep{done: trusted && !paused, commands: []string{product.Command + " routines trust " + name + " --yes --resume"}}
	switch {
	case !trusted:
		st.status = problem.Capitalize(rd.untrustedText())
		st.ask = "Trust " + name + " to run for real with what it can reach"
		switch {
		case paused:
			st.status += "; paused (" + words + ")"
			st.ask += ", and run it on its schedule (" + words + ")"
		case c.Schedule != "":
			st.status += ", so it can't run on its schedule (" + words + ")"
		}
		st.ask += "?"
		st.commands = append([]string{product.Command + " routines trust " + name + " --check --json   # show me what it can reach before asking"}, st.commands...)
	case paused:
		st.optional = true
		st.status = "Trusted, but paused: it doesn't run on its schedule (" + words + ")"
		st.ask = "Run " + name + " on its schedule (" + words + ")?"
	case c.Schedule != "":
		st.status = "Trusted; runs on its schedule: " + words
	default:
		st.status = "Trusted; it has no schedule, so it runs when started"
	}
	t.step = st
	return t
}

type onEvents struct{ h hooks.Hook }

func (t *onEvents) Name() string                 { return t.h.Name }
func (t *onEvents) Path() string                 { return t.h.Path }
func (t *onEvents) Description() string          { return t.h.Description }
func (t *onEvents) Source() string               { return t.h.Source }
func (t *onEvents) Settings() []settings.Setting { return t.h.Settings(hookStore.Key(t.h.Name, "")) }
func (t *onEvents) Store() *Store                { return hookStore }
func (t *onEvents) rateLimited() bool            { return true }
func (t *onEvents) noun() string                 { return "hook" }

func (t *onEvents) actions(as *Actions, name string) {
	as.add("fire", Routines.Name, "fire", name)
	as.add("fire-dry-run", Routines.Name, "fire", name, "--dry-run")
}

func (t *onEvents) stream() eventStream { return Stream{t.h.On.Stream} }

func (t *onEvents) approval() *trust.Trigger {
	return &trust.Trigger{Stream: t.h.On.Stream, Type: t.h.On.Type, Batch: t.h.Batch}
}

func (t *onEvents) describe(a *App, v *HookView, rd Readiness, _ time.Time) {
	v.On, v.Batch = a.labeledOn(t.approval()), t.h.Batch
	if rd.ConfigErr != nil {
		return
	}
	v.Rate, v.Staleness = rd.Config.Rate, settings.DurationText(rd.Config.Staleness)
}

func (t *onEvents) config(vals settings.Values, key func(string) string) (occurrence.Trigger, error) {
	tr := occurrence.Trigger{Rate: vals.Int(key("rate")), Batch: t.h.Batch}
	var err error
	tr.Staleness, err = vals.Duration(key("staleness"))
	return tr, err
}

func (t *onEvents) events(occ occurrence.Actual) ([]occurrence.Observed, error) {
	evs := occ.Observed()
	if len(evs) == 0 {
		return nil, fmt.Errorf("%s is a hook: it runs for an event, and this run has none (try it with one: `%s routines fire %s --event <file>`)", occ.Hook(), product.Command, occ.Hook())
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

func (t *onEvents) problems(a *App) (stopping, failing []problem.Problem) {
	if err := a.CheckOn(t.h.On); err != nil {
		found, _ := a.FindStream(t.h.On.Stream)
		return []problem.Problem{{What: fmt.Sprintf("it listens for %s, which its stream %s doesn't print (it declares %s)", t.h.On.Type, t.h.On.Stream, declaredText(found)),
			Fix: "edit on.type in its file to one of them and `" + product.Command + " routines update " + t.h.Name + " --from <file>`"}}, nil
	}
	return t.stream().problems(a)
}

func (t *onEvents) dependencies() Dependencies { return Dependencies{{Stream{t.h.On.Stream}, false}} }

func (t *onEvents) standing(_ *App, x *Hook, rd Readiness, _ time.Time) standing {
	s := standing{entry: runstatus.Routine{Enabled: rd.Config.Enabled, Stream: t.h.On.Stream}}
	switch {
	case rd.ConfigErr != nil:
		s.entry.Enabled, s.entry.Problem = true, rd.ConfigErr.Error()
		return s
	case rd.Config.Enabled:
		var own, stream []string
		for _, p := range rd.All() {
			if x.aboutStream(p) {
				stream = append(stream, t.h.On.Stream+" "+p.What)
			} else {
				own = append(own, p.Text())
			}
		}
		s.entry.Problem, s.entry.StreamProblem = strings.Join(own, "; "), strings.Join(stream, "; ")
		s.entry.TurnOn = rd.onlyTrust()
	}
	s.onClock, s.on = true, rd.Config.Enabled
	if rd.Config.Enabled && rd.runs() {
		s.hears = &t.h.On
	}
	return s
}

func (t *onEvents) sample(a *App, name string, ev occurrence.Observed) (occurrence.Actual, error) {
	if ev.Stream == "" {
		ev.Stream = t.h.On.Stream
	}
	if found, err := a.FindStream(ev.Stream); err == nil && !found.Declares(ev.Type) {
		return occurrence.Actual{}, fmt.Errorf("the stream %s doesn't print %s events: it declares %s", found.Name, ev.Type, declaredText(found))
	}
	return occurrence.Of(name, occurrence.Manual, ev), nil
}

func (t *onEvents) turnOn(a *App, x *Hook, rd Readiness) turnOnPlan {
	name, when := x.Name(), a.LabeledOn(t.h.On).String()
	out := turnOnPlan{resumes: !rd.Config.Enabled, ask: "turn it on (it runs when " + when + ")", done: "Turned " + name + " on: it runs when " + when}
	if !rd.trusted() {
		var why []string
		if rd.Untrusted != "" {
			why = append(why, rd.Untrusted)
		}
		for _, p := range rd.untrusted {
			why = append(why, p.Text())
		}
		out.step = &turnOnStep{status: problem.Capitalize(strings.Join(why, "; ")),
			ask: "Trust " + name + " (and what it depends on, if it isn't trusted) to run when its events come?",
			commands: []string{
				product.Command + " routines trust " + name + " --check --json   # show me what it acts on and can reach before asking",
				product.Command + " routines trust " + name + " --yes --resume",
			}}
	}
	return out
}

func (t *onEvents) writeWarning(writes []string) string {
	if len(writes) == 0 {
		return ""
	}
	return fmt.Sprintf("it can write (%s) and acts on outside event data: an event "+
		"from %s could try to steer what it writes. Its prompt gets the data marked untrusted, but if it needn't "+
		"write, read-only tools are safer; or let a program act on it", strings.Join(writes, ", "), t.h.On.Stream)
}
