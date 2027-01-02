package engine

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const (
	historyKey = "history:"
	theRuns    = "runs"
	theUnfiled = "unfiled"
	theGaps    = "gaps"

	fileAgain  = time.Minute
	rateWindow = time.Hour

	theClockIsSetBackBy = 24 * time.Hour
)

type runHistory struct {
	tending
	name     string
	of       string
	filed    runsFiled
	unfiled  unsaved
	costing  state.Value[string]
	gaps     state.NamedValue[history.Gaps]
	gapsFrom state.Value[time.Time]
	lined    state.Value[[]occurrence.Observed]
	held     state.Value[[]occurrence.Observed]
	looker   *Controller
}

type keptRuns = *archive.Archive[history.Entry]

type runsFiled struct {
	state.NamedStored[archive.ReadOnly[history.Entry], keptRuns]
}

func (*runsFiled) Called() string { return theRuns }

func (n *runHistory) runs() archive.ReadOnly[history.Entry] { return n.filed.Read() }

type whatRuns interface {
	present() bool
	itsJobs() pointers[*history.Entry]
	itsJobsAreFor() []occurrence.Observed
}

func (n *runHistory) Name() string { return n.name }
func (n *runHistory) Key() string  { return historyKey + n.name }

func (*runHistory) SaysNothingWhileWell() {}

func (n *runHistory) whose() whatRuns {
	of, _ := n.g.exists.At(n.of).(whatRuns)
	return of
}

func (n *runHistory) itsRuns() []*history.Entry {
	if of := n.whose(); of != nil {
		return of.itsJobs()
	}
	return nil
}

func (n *runHistory) isHeld(id string) bool {
	return slices.ContainsFunc(n.itsRuns(), func(r *history.Entry) bool { return r.ID == id })
}

func (n *runHistory) heldUp() []occurrence.Observed {
	if evs := n.held.Load(); evs != nil {
		return *evs
	}
	return nil
}

func (n *runHistory) hasALineOf(ev occurrence.Observed) bool {
	evs := n.lined.Load()
	return evs != nil && slices.ContainsFunc(*evs, ev.Is)
}

func (n *runHistory) hasLinesOf(w state.Write, these []occurrence.Observed) {
	has := func(ev occurrence.Observed) bool { return slices.ContainsFunc(these, ev.Is) }
	if held := n.heldUp(); slices.ContainsFunc(held, has) {
		n.held.Store(w, new(slices.DeleteFunc(slices.Clone(held), has)))
	}
	var lined []occurrence.Observed
	if of := n.whose(); of != nil {
		for _, ev := range of.itsJobsAreFor() {
			if has(ev) || n.hasALineOf(ev) {
				lined = append(lined, occurrence.Observed{ID: ev.ID, Stream: ev.Stream})
			}
		}
	}
	n.lined.Store(w, &lined)
}

func (n *runHistory) Implies() desired.Says {
	if n.runs().Empty() {
		return desired.Says{}
	}
	return desired.Says{Implies: []string{n.Key()}}
}

func (n *runHistory) belowTheApp() placeBelowTheApp {
	of := n.whose()
	return amongItsParts.onlyIf(of == nil || !of.present())
}

func (n *runHistory) joined(g *graph) {
	n.tending.joined(g)
	runs, err := history.Runs(g.app.Layout.History(), n.name, archive.Keep[history.Entry]{Newest: 3, Within: rateWindow, Until: history.Entry.Ended, BackTo: tookTime, As: inShort, OnDisk: true})
	if err != nil {
		logf("%s: its runs can't all be read: %v", n.name, err)
	}
	n.filed.Starts(runs, runs)
	runs.Tells(n.filed.Moved)
}

func isATimesRun(e history.Entry) bool { return e.Origin == occurrence.StoredClock && e.For != nil }

func (n *runHistory) latestTime(since, upTo time.Time) (at time.Time, id string) {
	looks := func(e *history.Entry) {
		if isATimesRun(*e) && e.For.After(occurrence.Later(since, at)) && e.For.Sub(upTo) < theClockIsSetBackBy {
			at, id = *e.For, e.ID
		}
	}
	if n.runs().EachKept(looks); id != "" {
		return at, id
	}
	if err := n.runs().Back(func() time.Time { return occurrence.Later(since, at) }, looks); err != nil {
		logf("%s: its runs since %s can't all be read, for the times it missed: %v", n.name, since.Format(time.RFC3339), err)
	}
	return at, id
}

func costMoney(e *history.Entry) bool { return e.Result != nil && e.Result.CostUSD > 0 }

func tookTime(e history.Entry) bool {
	return e.Outcome.Started() && (e.FinishedAt == nil || !e.FinishedAt.Equal(e.StartedAt))
}

func inShort(e history.Entry) history.Entry {
	kept := history.Entry{Run: e.Run, Unpriced: e.Unpriced, Counted: e.Counted, PlanLimit: e.PlanLimit, StandsAlone: e.StandsAlone, AskedAt: e.AskedAt, EventsNotKept: e.EventsNotKept, EventsNamed: e.EventsNamed}
	for _, ev := range e.Events {
		kept.Events = append(kept.Events, occurrence.Observed{ID: ev.ID, Stream: ev.Stream, At: ev.At})
	}
	if r := e.Result; r != nil {
		kept.Result = &llm.Result{Backend: r.Backend, CostUSD: r.CostUSD}
	}
	return kept
}

func (n *runHistory) judged(unfiled *string, hooks hooksGo) statustree.Verdict {
	v := statustree.Verdict{Problems: notSaved(unfiled, "the run history of "+n.name+" can't be saved"), Target: runstatus.Target{Hook: n.name}.Aimed("")}
	for i := range v.Problems {
		v.Problems[i].PassesPause = true
	}
	return hooks.shownIn(v)
}

func (n *runHistory) has(id string) (history.Entry, bool) {
	return n.runs().Newest(func(e history.Entry) bool { return e.ID == id })
}

func (n *runHistory) cantBeSaved() bool { return !n.g.has(n.Key()) || n.unfiled.why.Load() != nil }

func (n *runHistory) triesToSave(w state.Write) error {
	err := n.filed.Change(w, keptRuns.TriesToWrite)
	n.unfiled.saved(w, n.name+"'s run history", err)
	return err
}

func (n *runHistory) looksWhetherItCanBeSaved(_ context.Context, _ *App, again tryAgain) (ownChange[*runHistory], error) {
	if n.unfiled.why.Load() == nil {
		return nil, nil
	}
	return func(w state.Write, n *runHistory) error {
		if n.triesToSave(w) != nil {
			again(fileAgain)
		}
		return nil
	}, nil
}

func (n *runHistory) endsWhatACrashCutOff(_ context.Context, _ *App, again tryAgain) (ownChange[*runHistory], error) {
	if len(n.cutOff()) == 0 {
		return nil, nil
	}
	return func(w state.Write, n *runHistory) error {
		for _, e := range n.cutOff() {
			if err := n.filesAnEnd(w, n.endedByTheCrash(e)); err != nil {
				again(fileAgain)
				return nil
			}
		}
		return nil
	}, nil
}

func (n *runHistory) named(e history.Entry) history.Entry {
	if e.Hook = n.name; e.ID != "" {
		id, _ := e.Filed()
		return e.FiledAs(id)
	}
	return n.runs().Named(e, func(id string) bool { return n.isHeld(n.name + "/" + id) })
}

func (n *runHistory) files(w state.Write, e history.Entry) (history.Entry, error) {
	if r := e.Result; r != nil {
		e.Unpriced = r.Unpriced()
	}
	e = n.named(e)
	if costMoney(&e) {
		n.costing.Store(w, &e.ID)
	}
	_, there := n.has(e.ID)
	err := n.filed.Change(w, func(runs keptRuns) (err error) {
		if there {
			return runs.Change(e)
		}
		_, err = runs.Append(e)
		return err
	})
	if n.unfiled.saved(w, n.name+"'s run history", err); err == nil && n.knowsItsGaps() {
		n.gaps.Store(w, new(n.itsGaps().After(&e)))
	}
	if err == nil && e.Origin == occurrence.OnEvent {
		n.hasLinesOf(w, e.Covers().Events)
	}
	return e, err
}

func (n *runHistory) filesAnEnd(w state.Write, e history.Entry) error {
	_, err := n.files(w, e)
	return err
}

func (n *runHistory) drops(w state.Write, ids ...string) error {
	return n.filed.Change(w, func(runs keptRuns) error { return runs.Drop(ids...) })
}

func (n *runHistory) cutOff() (open []history.Entry) {
	n.runs().EachKept(func(e *history.Entry) {
		if !e.Ended() && !n.isHeld(e.ID) {
			open = append(open, *e)
		}
	})
	return open
}

func (n *runHistory) endedByTheCrash(e history.Entry) history.Entry {
	id, _ := e.Filed()
	if whole, err := n.runs().Get(id); err == nil {
		e = whole
	} else {
		logf("%s: what its run was for can't all be read: %v", e.ID, err)
	}
	e.Reason, e.ReasonSays = "interrupted: the daemon stopped during the run", said.Text{}
	if e.Outcome == runstatus.OutcomeQueued {
		e.Reason = "interrupted: the daemon stopped while the run waited for its turn"
	}
	e.Origin, e.FinishedAt, e.Outcome = cmp.Or(e.Origin, occurrence.StoredClock), new(time.Now()), runstatus.OutcomeFailed
	logf("%s: %s", n.name, e.Reason)
	return e
}

func (n *runHistory) newest(is func(history.Entry) bool) *runstatus.Run {
	if e, ran := n.runs().Newest(is); ran {
		return &e.Run
	}
	return nil
}

func isALastRun(e history.Entry) bool { return !occurrence.CatchesUp(e.Origin) }

func (g *graph) eachRun(do func(*history.Entry)) {
	for h := range all[*runHistory](g) {
		h.runs().EachKept(do)
		for _, e := range h.itsRuns() {
			do(e)
		}
	}
}

func settlesHowItGoes(e history.Entry) bool {
	return isALastRun(e) && e.Ended() && e.Outcome != runstatus.OutcomeStopped
}

func (n *runHistory) itsGaps() history.Gaps {
	if is := n.gaps.Load(); is != nil {
		return *is
	}
	return history.Gaps{}
}

func (n *runHistory) knowsItsGaps() bool { return n.gapsFrom.Load() != nil }
