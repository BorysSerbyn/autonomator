package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

func kindText(d automations.Definition) string {
	if d.On != nil {
		return "a " + calledOf(d) + " on events"
	}
	return "a " + calledOf(d)
}

func offerRuns(as *Offers, d automations.Definition, run, dry bool) {
	verb, dryRun, tree := "run", "dry-run", ""
	if d.On != nil {
		verb, dryRun, tree = "fire", "fire-dry-run", Hooks.Name()
	}
	if run {
		as.add(verb, tree, d.Name())
	}
	if dry {
		as.add(dryRun, tree, d.Name())
	}
}

func triggerApproval(d automations.Definition) *trust.Trigger {
	if d.On == nil {
		return nil
	}
	return &trust.Trigger{Stream: d.On.Stream, Type: d.On.Type, Batch: d.Batch, Expect: d.Expect}
}

func describeTrigger(a *App, d automations.Definition, v *HookFacts, rd readiness) {
	c := rd.Config
	if d.On == nil {
		v.Schedule = string(c.Schedule)
		if c.Schedule != "" {
			v.Staleness = settings.DurationText(c.Staleness)
		}
		return
	}
	v.On, v.Expect, v.Batch = a.labeledOn(triggerApproval(d)), d.Expect, d.Batch
	if !rd.broken() {
		v.Rate, v.Staleness = c.Rate, settings.DurationText(c.Staleness)
	}
}

func triggerConfig(d automations.Definition, vals settings.Values) (occurrence.Trigger, error) {
	if d.On == nil {
		if _, err := vals.Get(d.Key("schedule")); err != nil {
			return occurrence.Trigger{}, nil
		}
		t := occurrence.Trigger{Schedule: occurrence.Schedule(vals.String(d.Key("schedule")))}
		var err error
		t.Staleness, err = vals.Duration(d.Key("staleness"))
		return t, err
	}
	t := occurrence.Trigger{Rate: vals.Int(d.Key("rate")), Batch: d.Batch}
	var err error
	if t.Staleness, err = vals.Duration(d.Key("staleness")); err != nil || d.Expect == nil {
		return t, err
	}
	t.Expect, err = d.Expect.Expectation("expect")
	return t, err
}

func eventsOf(d automations.Definition, occ occurrence.Actual) ([]occurrence.Observed, error) {
	if d.On == nil {
		return nil, nil
	}
	evs := occ.Observed()
	if len(evs) == 0 {
		return nil, said.Errorf("%s runs on events, and this run has none (give it one: `%s`)", occ.Hook(), said.Cmd(Hooks.Name(), "fire", occ.Hook(), "--event", "<file>"))
	}
	return evs, nil
}

func recall(a *App, d automations.Definition, g runstatus.Gap) (occurrence.Actual, error) {
	if d.On == nil {
		origin := occurrence.CatchUp
		if g.Origin == occurrence.Backfill {
			origin = occurrence.Backfill
		}
		return occurrence.At(d.Name(), origin, g.At.Local()), nil
	}
	e, err := a.runEntry(g.Run)
	if err != nil {
		return occurrence.Actual{}, err
	}
	if len(e.Events) == 0 {
		return occurrence.Actual{}, fmt.Errorf("%s: its event wasn't kept", g.Occurrence)
	}
	return occurrence.Of(d.Name(), occurrence.CatchUp, e.Events...), nil
}

type streamOffer struct {
	name   string
	events streams.Events
	paused bool
}

func (s *Stream) Offers() any {
	if d, p := s.definition(); p == nil {
		return streamOffer{s.name, d.Events, s.paused()}
	}
	return nil
}

func (n *automation) triggerProblems(d automations.Definition, offered []any) []problem.Problem {
	on := d.On
	if on == nil {
		return nil
	}
	declared, known := streams.Events(nil), false
	if b, ok := builtIn(on.Stream); ok && !slices.ContainsFunc(n.edges(), func(e edge) bool { return e.to.Key() == streamKey+on.Stream }) {
		declared, known = b.Events, true
	}
	var out []problem.Problem
	for _, o := range offered {
		if s, ok := o.(streamOffer); ok && s.name == on.Stream {
			declared, known = s.events, true
			if s.paused {
				out = append(out, problem.Problem{What: said.T(d.Name() + ": its stream " + on.Stream + " is paused"),
					Fix: said.T(said.Cmd("streams", "resume", on.Stream)), Severity: problem.Error, Opens: runstatus.Target{Stream: on.Stream}.Aimed("")})
			}
		}
	}
	if !known || on.Type == "" || declared.Prints(on.Type) {
		return out
	}
	return append(out, problem.Problem{What: said.T(d.Name() + ": it listens for " + on.Type + ", which its stream " + on.Stream + " doesn't print (it declares " + declaredText(declared) + ")"),
		Fix: said.T("edit on.type in its file to one of them and `", said.Cmd(Hooks.Name(), "update", d.Name(), "--from", "<file>"), "`"), Severity: problem.Error})
}

func triggerDependencies(a *App, d automations.Definition) Dependencies {
	if d.On == nil || a.hearsBuiltIn(d.On.Stream) {
		return nil
	}
	return Dependencies{{newStream(d.On.Stream), false}}
}

func sampled(a *App, d automations.Definition, ev occurrence.Observed) (occurrence.Actual, error) {
	name := d.Name()
	if d.On == nil {
		return occurrence.Actual{}, said.Errorf("%s doesn't run on events: run it without one (`%s`)", name, said.Cmd("run", name))
	}
	if ev.Stream == "" {
		ev.Stream = d.On.Stream
	}
	expected := d.Expect != nil && ev.Type == occurrence.Missed
	if found, err := a.heardEvents(ev.Stream); err == nil && !found.Prints(ev.Type) && !expected {
		return occurrence.Actual{}, fmt.Errorf("the stream %s doesn't print %s events: it declares %s", ev.Stream, ev.Type, declaredText(found))
	}
	return occurrence.Of(name, occurrence.Manual, ev), nil
}

func turnOnOf(a *App, d automations.Definition, rd readiness) TurnOn {
	c, name := rd.Config, d.Name()
	if d.On == nil {
		return TurnOn{Resumes: c.Schedule != "" && !c.Enabled, Resume: said.T("run it on its schedule (", said.ScheduleOf(string(c.Schedule)), ")"),
			Resumed: said.T("Resumed " + name + ": it runs on its schedule")}
	}
	when := a.LabeledOn(*d.On).String()
	return TurnOn{Resumes: !c.Enabled, Resume: said.T("turn it on (it runs when " + when + ")"), Resumed: said.T("Turned " + name + " on: it runs when " + when)}
}

func writeWarning(d automations.Definition, writes []string) string {
	if d.On == nil || len(writes) == 0 {
		return ""
	}
	return fmt.Sprintf("it can write (%s) and acts on outside event data: an event "+
		"from %s could try to steer what it writes. Its prompt gets the data marked untrusted, but if it needn't "+
		"write, read-only tools are safer; or let a program act on it", strings.Join(writes, ", "), d.On.Stream)
}
