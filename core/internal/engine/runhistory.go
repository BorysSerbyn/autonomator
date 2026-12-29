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
	theTurns     = "turns"
	whatRunsCost = "what its runs cost"

	thatItCantBeSaved = "unfiled"

	fileAgain  = time.Minute
	rateWindow = time.Hour
)

type runHistory struct {
	tending
	name    string
	of      string
	runs    *archive.Archive[history.Entry]
	unfiled unsaved
}

type whatRuns interface {
	present() bool
	runsNow() []history.Entry
	stillReads(now time.Time) (since time.Time, resumesFrom string)
}

func (n *runHistory) Name() string { return n.name }
func (n *runHistory) Key() string  { return historyKey + n.name }

func (n *runHistory) whose() whatRuns {
	of, _ := n.g.exists.At(n.of).(whatRuns)
	return of
}

func (n *runHistory) itsRuns() []history.Entry {
	if of := n.whose(); of != nil {
		return of.runsNow()
	}
	return nil
}

func (n *runHistory) isHeld(e history.Entry) bool {
	return slices.ContainsFunc(n.itsRuns(), func(r history.Entry) bool { return r.ID == e.ID })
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
	g.tellsWhatMoved(n, whatRunsCost, n.runs, anyone, func() string {
		e, _ := n.runs.Newest(costMoney)
		return e.ID
	})
}

func isAHistory(key string) bool { return strings.HasPrefix(key, historyKey) }

func costMoney(e history.Entry) bool { return e.Result != nil && e.Result.CostUSD > 0 }

func (n *runHistory) isDoneWith(e history.Entry) bool {
	return e.Ended() && !n.isHeld(e)
}

func tookTime(e history.Entry) bool {
	return e.Outcome.Started() && (e.FinishedAt == nil || e.FinishedAt.After(e.StartedAt))
}

func inShort(e history.Entry) history.Entry {
	kept := history.Entry{Run: e.Run, Unpriced: e.Unpriced, Counted: e.Counted, EventsNotKept: e.EventsNotKept}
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

func (n *runHistory) lacks(e history.Entry) bool {
	has, kept := n.has(e.ID)
	return e.Began() && (!kept || !has.Ended() && (e.Ended() || has.Backend != e.Backend || has.SessionID != e.SessionID))
}

func (n *runHistory) hasItsEnd(e history.Entry) bool { return e.Ended() && !n.lacks(e) }

func (n *runHistory) cantBeSaved() bool { return n.unfiled.why.Load() != nil }

func (n *runHistory) writesDown(_ context.Context, _ *App, again tryAgain) (ownChange[*runHistory], error) {
	if !slices.ContainsFunc(n.itsRuns(), n.lacks) {
		return nil, nil
	}
	return func(n *runHistory) error {
		for _, e := range n.itsRuns() {
			if n.lacks(e) && n.files(e) != nil {
				again(fileAgain)
				break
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

func (n *runHistory) cutOff() []history.Entry {
	return slices.DeleteFunc(n.runs.Kept(), func(e history.Entry) bool { return e.Ended() || n.isHeld(e) })
}

func (n *runHistory) endsWhatWasCutOff(_ context.Context, _ *App, again tryAgain) (ownChange[*runHistory], error) {
	if len(n.cutOff()) == 0 {
		return nil, nil
	}
	return func(n *runHistory) error {
		for _, e := range n.cutOff() {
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
			if n.files(e) != nil {
				again(fileAgain)
				break
			}
		}
		return nil
	}, nil
}

func (n *runHistory) lastRun() *runstatus.Run {
	if e, ran := n.runs.Newest(isALastRun); ran {
		return &e.Run
	}
	return nil
}

func isALastRun(e history.Entry) bool { return !occurrence.CatchesUp(e.Origin) }
