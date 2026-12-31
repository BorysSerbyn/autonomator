package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	SetOffByHand     = dispatch.ByHand
	SetOffByATime    = dispatch.ByATime
	SetOffByAnEvent  = dispatch.ByAnEvent
	SetOffByNone     = dispatch.ByNone
	SetOffByMissing  = dispatch.ByMissing
	SetOffByAGap     = dispatch.ByAGap
	StateChanges     = string(stateChanges)
	WhatsAskedFor    = whatsAskedFor
	TheClock         = theClock
	JobsComeInWithin = dispatch.Lately
	ItTicked         = theTick
	ItsPlace         = itsPlace
	ItsJobs          = theJobs
	ItsRuns          = theRuns
	ItsGaps          = theGaps
	ItsUnfiled       = theUnfiled
)

const (
	Running  = "running"
	Starting = "starting"
	Queued   = "queued"
	Held     = "held"
	Over     = "over"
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
			is.Each = append(is.Each, AutomationAtWork{r.asDrawn(), triggersOf(n.automator), triggersOf(n.runsMissed), triggersOf(n.runsGaps)})
		}
	}
	for _, s := range streams.Rows {
		is.Streams = append(is.Streams, StreamFacts{Name: s.Name, Mode: s.Mode, Interval: s.Interval, Node: s.Node, Held: s.Held, Events: s.Events})
	}
	for _, j := range g.disp.Jobs() {
		is.Jobs = append(is.Jobs, jobFacts(j))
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

func triggersOf[In input, Out output](f *flow[In, Out]) (each []TriggerFacts) {
	for _, t := range evaluating.Now(f.triggers) {
		if t.inForce() {
			w := t.wants()
			each = append(each, TriggerFacts{w.stream, w.event, w.part})
		}
	}
	return each
}

func (g *graph) endedLast() (last *runstatus.Run) {
	for n := range all[*automation](g) {
		if ended := latestOf(n.itsJobs(), []runsRead{n.history().read()}).ended; ended != nil && ended.Outcome.Started() && (last == nil || last.FinishedAt.Before(*ended.FinishedAt)) {
			last = ended
		}
	}
	return last
}

func jobFacts(j dispatch.Listed) JobFacts {
	is := JobFacts{Of: j.Why.Hook(), Taken: j.Taken, SetOffBy: j.From, Place: j.Place, For: j.Why.At(), Came: j.Came, LateAfter: j.LateAfter}
	is.Stands = map[dispatch.Standing]string{dispatch.Goes: Starting, dispatch.Queued: Queued, dispatch.Held: Held, dispatch.Over: Over}[j.Standing]
	for _, ev := range j.Why.Observed() {
		is.Events = append(is.Events, ev.Type)
	}
	r, does := j.Work.(*automationRun)
	if !does {
		return is
	}
	is.DryRun, is.Extra = r.dryRun, r.extra != ""
	if r.started.IsZero() {
		if j.Line != nil {
			is.WaitsFor = j.Line.Reason
		}
		return is
	}
	is.Stands = Running
	is.Runs = &RunsFacts{Since: r.started, StopsBy: r.started.Add(r.def.Config.Timeout), Folder: r.def.Config.WorkFolder}
	if p := r.def.Program; p != nil {
		is.Runs.Executable = p.Executable
	}
	for _, l := range actionDependencies(r.def.Definition) {
		if name, plugin := strings.CutPrefix(l.To, pluginKey); plugin && !slices.Contains(is.Runs.Uses, name) {
			is.Runs.Uses = append(is.Runs.Uses, name)
		}
	}
	return is
}
