package engine

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const (
	historyKey   = "history:"
	theRuns      = "runs"
	theUnwritten = "unwritten"

	fileAgain  = time.Minute
	rateWindow = time.Hour
)

type runHistory struct {
	tending
	name    string
	of      string
	runs    *archive.Archive[history.Entry]
	unfiled unsaved
	costing value[string]
}

type whatRuns interface {
	present() bool
	runsNow() []*history.Entry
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
		return of.runsNow()
	}
	return nil
}

func (n *runHistory) isHeld(e history.Entry) bool {
	return slices.ContainsFunc(n.itsRuns(), func(r *history.Entry) bool { return r.ID == e.ID })
}

func (n *runHistory) Implies() desired.Says {
	if n.runs.Empty() {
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
	var err error
	if n.runs, err = history.Runs(g.app.Layout.History(), n.name, archive.Keep[history.Entry]{Newest: 3, Within: rateWindow, Until: n.isDoneWith, BackTo: tookTime, As: inShort, OnDisk: true}); err != nil {
		logf("%s: its runs can't all be read: %v", n.name, err)
	}
	g.tells(n, theRuns, n.runs, whoeverNamesIt)
}

func costMoney(e *history.Entry) bool { return e.Result != nil && e.Result.CostUSD > 0 }

func isAHistory(key string) bool { return strings.HasPrefix(key, historyKey) }

func (n *runHistory) isDoneWith(e history.Entry) bool {
	return e.Ended() && !n.isHeld(e)
}

func tookTime(e history.Entry) bool {
	return e.Outcome.Started() && (e.FinishedAt == nil || e.FinishedAt.After(e.StartedAt))
}

func inShort(e history.Entry) history.Entry {
	kept := history.Entry{Run: e.Run, Unpriced: e.Unpriced, Counted: e.Counted, PlanLimit: e.PlanLimit, EventsNotKept: e.EventsNotKept, EventsNamed: e.EventsNamed}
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
	return n.runs.Newest(func(e history.Entry) bool { return e.ID == id })
}

func (n *runHistory) lacks(e *history.Entry) bool {
	has, kept := n.has(e.ID)
	return e.Began() && (!kept || !has.Ended() && (e.Ended() || has.Backend != e.Backend || has.SessionID != e.SessionID))
}

func (n *runHistory) hasItsEnd(e *history.Entry) bool { return e.Ended() && !n.lacks(e) }

func (n *runHistory) cantBeSaved() bool { return !n.g.has(n.Key()) || n.unfiled.why.Load() != nil }

func (n *runHistory) writesDown(_ context.Context, _ *App, again tryAgain) (ownChange[*runHistory], error) {
	if !slices.ContainsFunc(n.itsRuns(), n.lacks) && len(n.cutOff()) == 0 {
		return nil, nil
	}
	return func(n *runHistory) error {
		for _, e := range n.itsRuns() {
			if costMoney(e) {
				n.costing.Store(&e.ID)
			}
		}
		for _, e := range n.itsRuns() {
			if n.lacks(e) && n.files(*e) != nil {
				again(fileAgain)
				return nil
			}
		}
		for _, e := range n.cutOff() {
			if n.files(n.endedByTheCrash(e)) != nil {
				again(fileAgain)
				return nil
			}
		}
		return nil
	}, nil
}

func (n *runHistory) files(e history.Entry) error {
	var err error
	if _, there := n.has(e.ID); there {
		err = n.runs.Change(e)
	} else {
		_, err = n.runs.Append(e)
	}
	n.unfiled.saved(n.name+"'s run history", err)
	return err
}

func (n *runHistory) cutOff() (open []history.Entry) {
	n.runs.EachKept(func(e *history.Entry) {
		if !e.Ended() && !n.isHeld(*e) {
			open = append(open, *e)
		}
	})
	return open
}

func (n *runHistory) endedByTheCrash(e history.Entry) history.Entry {
	id, _ := e.Filed()
	if whole, err := n.runs.Get(id); err == nil {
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
	if e, ran := n.runs.Newest(is); ran {
		return &e.Run
	}
	return nil
}

func isALastRun(e history.Entry) bool { return !occurrence.CatchesUp(e.Origin) }

func (g *graph) eachRun(do func(*history.Entry)) {
	for h := range all[*runHistory](g) {
		h.runs.EachKept(do)
		for _, e := range h.itsRuns() {
			do(e)
		}
	}
}

func settlesHowItGoes(e history.Entry) bool {
	return isALastRun(e) && e.Ended() && e.Outcome != runstatus.OutcomeStopped
}
