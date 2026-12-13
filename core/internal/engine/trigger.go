package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/vocabulary"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/schedule"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

type trigger interface {
	called(action string) string
	try(a *App, name string) string
	actions(as *Actions, name string, run, dry bool)
	config(vals settings.Values, key func(string) string) (occurrence.Trigger, error)
	approval() *trust.Trigger
	problems(a *App) (stopping, failing []problem.Problem)
	dependencies() Dependencies
	stream() eventStream
	events(occ occurrence.Actual) ([]occurrence.Observed, error)
	recall(a *App, hook string, g runstatus.Gap) (occurrence.Actual, error)
	standing(a *App, x *Hook, rd Readiness, now time.Time) standing
	turnOn(a *App, x *Hook, rd Readiness) TurnOn
	sample(a *App, name string, ev occurrence.Observed) (occurrence.Actual, error)
	writeWarning(writes []string) string
	rateLimited() bool
	describe(a *App, v *HookView, rd Readiness, now time.Time)
}

type standing struct {
	entry   runstatus.Entry
	onClock bool
	on      bool
	hears   *hooks.On
}

type onSchedule struct{}

func (onSchedule) called(action string) string { return "a " + action }

func (onSchedule) try(_ *App, name string) string {
	return "Try it: " + product.Command + " run " + name + " --dry-run"
}

func (onSchedule) actions(as *Actions, name string, run, dry bool) {
	if run {
		as.add("run", "start", name)
	}
	if dry {
		as.add("dry-run", "start", name, "--dry-run")
	}
}

func (onSchedule) stream() eventStream                                 { return theClock{} }
func (onSchedule) approval() *trust.Trigger                            { return nil }
func (onSchedule) problems(*App) (stopping, failing []problem.Problem) { return nil, nil }
func (onSchedule) dependencies() Dependencies                          { return nil }
func (onSchedule) writeWarning([]string) string                        { return "" }
func (onSchedule) rateLimited() bool                                   { return false }

func (onSchedule) describe(_ *App, v *HookView, rd Readiness, _ time.Time) {
	c := rd.Config
	v.Schedule, v.When = string(c.Schedule), "By hand"
	if c.Schedule != "" {
		v.When = schedule.Text(string(c.Schedule))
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
	return occurrence.Actual{}, fmt.Errorf("%s doesn't run on events: run it without one (`%s run %s`)", name, product.Command, name)
}

func (onSchedule) standing(_ *App, x *Hook, rd Readiness, now time.Time) standing {
	c, e := rd.Config, x.entry(rd)
	err := c.Schedule.Check()
	if c.Schedule != "" && err != nil {
		e.Problems = append(e.Problems, runstatus.Problem{Text: err.Error()})
	}
	if (rd.broken || (c.Schedule != "" && (err != nil || c.Enabled))) && !rd.runs() {
		return standing{entry: e, onClock: rd.onlyTrust()}
	}
	e.NextRunAt = c.Next(x.Name(), now)
	return standing{entry: e, onClock: true, on: c.Enabled}
}

func (onSchedule) turnOn(_ *App, x *Hook, rd Readiness) TurnOn {
	c := rd.Config
	name, when := x.Name(), schedule.Text(string(c.Schedule))
	paused := c.Schedule != "" && !c.Enabled
	trusted := rd.trusted()
	t := TurnOn{Resumes: paused, Resume: "run it on its schedule (" + when + ")", Resumed: "Resumed " + name + ": it runs on its schedule",
		SetupStep: SetupStep{Step: StepTurnOn, Subject: name, Title: "Turn on " + name, Done: trusted && !paused}}
	st := &t.SetupStep
	st.does("turn-on", vocabulary.ClockNouns, "trust", name, "--yes", "--resume")
	switch {
	case !trusted:
		st.Actions[0].Label, st.Actions[0].Review = reviewedTurnOnLabel, true
		st.Status = words.Capitalize(rd.untrustedText())
		st.Ask = "Trust " + name + " to run for real with what it can reach"
		switch {
		case paused:
			st.Status += "; paused (" + when + ")"
			st.Ask += ", and run it on its schedule (" + when + ")"
		case c.Schedule != "":
			st.Status += ", so it can't run on its schedule (" + when + ")"
		}
		st.Ask += "?"
		st.Commands = append([]string{product.Command + " " + vocabulary.ClockNouns + " trust " + name + " --check --json   # show me what it can reach before asking"}, st.Commands...)
	case paused:
		st.Optional = true
		st.Status = "Trusted, but paused: it doesn't run on its schedule (" + when + ")"
		st.Ask = "Run " + name + " on its schedule (" + when + ")?"
	case c.Schedule != "":
		st.Status = "Trusted; runs on its schedule: " + when
	default:
		st.Status = "Trusted; it has no schedule, so it runs when started"
	}
	return t
}

type onEvents struct {
	name  string
	on    hooks.On
	batch bool
}

func (t *onEvents) rateLimited() bool { return true }

func (t *onEvents) called(action string) string { return "a " + action + " on events" }

func (t *onEvents) try(a *App, name string) string {
	return "It runs when " + a.LabeledOn(t.on).String() + ". Try it with a sample event: " + product.Command + " run " + name + " --event <file> --dry-run"
}

func (t *onEvents) actions(as *Actions, name string, run, dry bool) {
	if run {
		as.add("fire", vocabulary.EventNouns, "fire", name)
	}
	if dry {
		as.add("fire-dry-run", vocabulary.EventNouns, "fire", name, "--dry-run")
	}
}

func (t *onEvents) stream() eventStream { return Stream{t.on.Stream} }

func (t *onEvents) approval() *trust.Trigger {
	return &trust.Trigger{Stream: t.on.Stream, Type: t.on.Type, Batch: t.batch}
}

func (t *onEvents) describe(a *App, v *HookView, rd Readiness, _ time.Time) {
	v.On, v.Batch = a.labeledOn(t.approval()), t.batch
	v.When = v.On.When()
	if rd.broken {
		return
	}
	v.Rate, v.Staleness = rd.Config.Rate, settings.DurationText(rd.Config.Staleness)
}

func (t *onEvents) config(vals settings.Values, key func(string) string) (occurrence.Trigger, error) {
	tr := occurrence.Trigger{Rate: vals.Int(key("rate")), Batch: t.batch}
	var err error
	tr.Staleness, err = vals.Duration(key("staleness"))
	return tr, err
}

func (t *onEvents) events(occ occurrence.Actual) ([]occurrence.Observed, error) {
	evs := occ.Observed()
	if len(evs) == 0 {
		return nil, fmt.Errorf("%s runs on events, and this run has none (give it one: `%s run %s --event <file>`)", occ.Hook(), product.Command, occ.Hook())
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
	if err := a.CheckOn(t.on); err != nil {
		found, _ := a.FindStream(t.on.Stream)
		return []problem.Problem{{What: fmt.Sprintf("it listens for %s, which its stream %s doesn't print (it declares %s)", t.on.Type, t.on.Stream, declaredText(found)),
			Fix: "edit on.type in its file to one of them and `" + product.Command + " " + vocabulary.EventNouns + " update " + t.name + " --from <file>`"}}, nil
	}
	return t.stream().problems(a)
}

func (t *onEvents) dependencies() Dependencies { return Dependencies{{Stream{t.on.Stream}, false}} }

func (t *onEvents) standing(_ *App, x *Hook, rd Readiness, _ time.Time) standing {
	e := x.entry(rd)
	e.Stream = t.on.Stream
	if rd.broken {
		return standing{entry: e}
	}
	s := standing{entry: e, onClock: true, on: rd.Config.Enabled}
	if rd.Config.Enabled && rd.runs() {
		s.hears = &t.on
	}
	return s
}

func (t *onEvents) sample(a *App, name string, ev occurrence.Observed) (occurrence.Actual, error) {
	if ev.Stream == "" {
		ev.Stream = t.on.Stream
	}
	if found, err := a.FindStream(ev.Stream); err == nil && !found.Declares(ev.Type) {
		return occurrence.Actual{}, fmt.Errorf("the stream %s doesn't print %s events: it declares %s", found.Name, ev.Type, declaredText(found))
	}
	return occurrence.Of(name, occurrence.Manual, ev), nil
}

func (t *onEvents) turnOn(a *App, x *Hook, rd Readiness) TurnOn {
	name, when := x.Name(), a.LabeledOn(t.on).String()
	out := TurnOn{Resumes: !rd.Config.Enabled, Resume: "turn it on (it runs when " + when + ")", Resumed: "Turned " + name + " on: it runs when " + when}
	if !rd.trusted() {
		var why []string
		for _, p := range rd.untrusted {
			why = append(why, p.Text())
		}
		out.SetupStep = SetupStep{Step: StepTurnOn, Subject: name, Title: "Turn on " + name, Status: words.Capitalize(strings.Join(why, "; ")),
			Ask:      "Trust " + name + " (and what it depends on, if it isn't trusted) to run when its events come?",
			Commands: []string{product.Command + " " + vocabulary.EventNouns + " trust " + name + " --check --json   # show me what it acts on and can reach before asking"}}
		out.does("turn-on", vocabulary.EventNouns, "trust", name, "--yes", "--resume")
		out.Actions[0].Label, out.Actions[0].Review = reviewedTurnOnLabel, true
	}
	return out
}

func (t *onEvents) writeWarning(writes []string) string {
	if len(writes) == 0 {
		return ""
	}
	return fmt.Sprintf("it can write (%s) and acts on outside event data: an event "+
		"from %s could try to steer what it writes. Its prompt gets the data marked untrusted, but if it needn't "+
		"write, read-only tools are safer; or let a program act on it", strings.Join(writes, ", "), t.on.Stream)
}
