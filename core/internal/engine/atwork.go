package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	SetOffByHand     = "by hand"
	SetOffByATime    = "a time"
	SetOffByAnEvent  = "an event"
	SetOffByNone     = "no event came"
	SetOffByMissing  = "it missed one"
	SetOffByAGap     = "a gap"
	StateChanges     = stateChanges
	WhatsAskedFor    = whatsAskedFor
	TheClock         = theClock
	JobsComeInWithin = dispatch.Lately
	ItStillOwes      = stillOwes
	ItsJobs          = theJobs
	ItsRuns          = theRuns
	ItsGaps          = theGaps
	ItsUnfiled       = theUnfiled
)

func (g *graph) automationsFacts() *AutomationsFacts {
	rows, _, known := g.theApp().hookRows.Last()
	streams, _, alsoKnown := g.theApp().streamRows.Last()
	if !known || !alsoKnown {
		return nil
	}
	is := &AutomationsFacts{Each: []AutomationAtWork{}, Jobs: []JobFacts{}, EndedLast: g.endedLast()}
	for _, r := range rows.Rows {
		if n := g.automation(r.Name); n != nil {
			is.Each = append(is.Each, n.atWork(r.asDrawn()))
		}
	}
	for _, b := range rows.Broken {
		if n := g.automation(b.Name); n != nil {
			unread := n.atWork(HookFacts{Entry: runstatus.Entry{Name: n.name}, Node: describedNow(n)})
			unread.Unread = true
			is.Each = append(is.Each, unread)
		}
	}
	for _, s := range streams.Rows {
		is.Streams = append(is.Streams, StreamFacts{Name: s.Name, Mode: s.Mode, Interval: s.Interval, Node: s.Node, Held: s.Held, Events: s.Events})
	}
	for _, a := range is.Each {
		for _, t := range a.RunIt {
			if !isAlwaysThere(t.Stream) && !slices.ContainsFunc(is.Streams, func(s StreamFacts) bool { return s.Name == t.Stream }) {
				is.Streams = append(is.Streams, g.notListed(t.Stream))
			}
		}
	}
	for _, j := range g.disp.Jobs() {
		is.Jobs = append(is.Jobs, jobFacts(j))
	}
	return is
}

func (n *automation) atWork(as HookFacts) AutomationAtWork {
	return AutomationAtWork{HookFacts: as, RunIt: whatWakes(n.automator), RunMissed: n.hookAtWork(n.runsMissed), RunGaps: n.hookAtWork(n.runsGaps)}
}

func (n *automation) hookAtWork(h *Actuator) HookAtWork {
	is := HookAtWork{Does: h.does.short}
	for _, t := range evaluating.Now(h.triggers) {
		if evaluating.Now(t.inForce()) {
			for _, narrower := range t.covers {
				is.Triggers = append(is.Triggers, TriggerFacts{Stream: stateChanges, Part: narrower.part})
			}
		}
	}
	return is
}

func isAlwaysThere(stream string) bool { return stream == theClock || stream == whatsAskedFor }

func (g *graph) notListed(stream string) (is StreamFacts) {
	is.Name = stream
	if s, hears := g.app.heardBuiltIn(stream); hears {
		is.Mode, is.Events = s.Mode, eventFacts(s.Events)
	}
	if of, _ := g.streamCalled(stream); of != nil {
		is.Node = describedNow(of)
	}
	return is
}

func describedNow(of thing) (is runstatus.Node) {
	if status, _, known := of.tendedBy().status.Last(); known {
		is = status.Describe()
	}
	return is
}

func (f *HookFacts) asDrawn() HookFacts {
	is := HookFacts{Entry: f.Entry, Node: f.Node, Called: f.Called, On: f.On, Expect: f.Expect, Schedule: f.Schedule, EachRun: f.EachRun}
	if is.Node.TendedBy = nil; f.Program != nil {
		is.Program = &ProgramFacts{Executable: f.Program.Executable, Writes: f.Program.Writes}
	}
	return is
}

func whatWakes(h *Automator) (each []TriggerFacts) {
	for _, t := range evaluating.Now(h.triggers) {
		each = append(each, TriggerFacts{Stream: t.Stream, Event: t.Event})
	}
	return each
}

func (g *graph) endedLast() (last *runstatus.Run) {
	for n := range all[*automation](g) {
		ended := n.history().newest(ranToItsEnd)
		for _, e := range n.itsJobs() {
			if ranToItsEnd(*e) {
				ended = &e.Run
			}
		}
		if ended != nil && (last == nil || last.FinishedAt.Before(*ended.FinishedAt)) {
			last = ended
		}
	}
	return last
}

func ranToItsEnd(e history.Entry) bool {
	return e.Ended() && e.Outcome.Started() && e.FinishedAt != nil && e.StartedAt.Before(*e.FinishedAt)
}

func jobFacts(j dispatch.Listed) JobFacts {
	r := j.Work.(*automationRun)
	is := JobFacts{Of: r.n.name, Taken: j.Taken, SetOffBy: r.setOffBy(j.Why), Stands: j.Standing, Place: j.Place, For: j.Why.At(), Came: j.Came, LateAfter: j.LateAfter, DryRun: r.dryRun, Extra: r.extra != ""}
	for _, ev := range r.wholeBatch(j.Why).Observed() {
		is.Events = append(is.Events, ev.Type)
	}
	switch {
	case j.HeldUp:
		is.WaitsFor = r.n.whatHoldsItUp()
	case j.Standing != dispatch.Goes:
	case !r.started.IsZero():
		is.Stands, is.Runs = Running, r.runsAt()
	default:
		if is.Stands = Starting; j.Line != nil {
			is.WaitsFor = j.Line.Reason
		}
	}
	return is
}

func (n *automation) whatHoldsItUp() string {
	for _, p := range n.assess().keepsItFromRunning() {
		return p.What.String()
	}
	return "its rate: it ran as often as it may in an hour"
}

func (r *automationRun) setOffBy(why occurrence.Actual) string {
	switch evs := why.Observed(); {
	case r.gap != nil:
		return SetOffByAGap
	case r.missed && why.IsATime():
		return SetOffByMissing
	case r.byHand():
		return SetOffByHand
	case why.IsATime():
		return SetOffByATime
	case len(evs) > 0 && evs[len(evs)-1].Type == occurrence.Missed:
		return SetOffByNone
	}
	return SetOffByAnEvent
}

func (r *automationRun) wholeBatch(why occurrence.Actual) occurrence.Actual {
	switch {
	case !r.started.IsZero():
		return r.occ
	case r.isDue():
		return r.n.withItsBatch(why)
	}
	return why
}

func (r *automationRun) runsAt() *RunsFacts {
	is := &RunsFacts{Since: r.started, StopsBy: r.started.Add(r.def.Config.Timeout), Folder: r.def.Config.WorkFolder}
	if p := r.def.Program; p != nil {
		is.Executable = p.Executable
	}
	for _, l := range actionDependencies(r.def.Definition) {
		if name, plugin := strings.CutPrefix(l.To, pluginKey); plugin && !slices.Contains(is.Uses, name) {
			is.Uses = append(is.Uses, name)
		}
	}
	return is
}
