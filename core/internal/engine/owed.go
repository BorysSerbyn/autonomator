package engine

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const turnedAwayAtOnce = 100

func (n *automation) timesMissed() []time.Time {
	return slices.DeleteFunc(n.timesOwed(n.g.clock().read().lastTick()), n.hasAJobFor)
}

func (n *automation) hasAJobFor(at time.Time) bool {
	return slices.ContainsFunc(n.jobs(), func(j itsJob) bool { return j.Is.occ.IsATime() && j.Is.occ.At().Equal(at) })
}

func (n *automation) newestTimeAJobIsFor() (at time.Time) {
	for _, j := range n.jobs() {
		if j.Is.occ.IsATime() {
			at = occurrence.Later(at, j.Is.occ.At())
		}
	}
	return at
}

func (n *appNode) saysWhoStillOwes(looper.Turn) (looper.Change[*appNode], error) {
	var owe []*automation
	for of := range all[*automation](n.g) {
		if of.stillOwesSome() {
			owe = append(owe, of)
		}
	}
	if len(owe) == 0 {
		return nil, nil
	}
	return func(w looper.Write, n *appNode) error {
		for _, of := range owe {
			of.owedLast.Store(w, new(n.g.clock().read().at))
		}
		return nil
	}, nil
}

func (n *automation) stillOwesSome() bool {
	off, _ := n.whyOff(evaluating.Now(n.set))
	return n.catchesUp() || len(n.jobs()) > 0 || n.onSince.Load() != nil && (off != "" || n.isToStartOver()) || len(n.timesMissed()) > 0
}

func (n *runHistory) turnsAwayWhatWontRun(on looper.Turn) (looper.Change[*runHistory], error) {
	of := n.g.automation(n.name)
	if of == nil || n.cantBeSaved() || len(of.wontRun(time.Now())) == 0 {
		return nil, nil
	}
	return func(w looper.Write, n *runHistory) error {
		away := of.wontRun(time.Now())
		if len(away) > turnedAwayAtOnce {
			away = away[:turnedAwayAtOnce]
			on.Again(time.Millisecond)
		}
		return of.turnsAway(w, away...)
	}, nil
}

func (n *automation) wontRun(now time.Time) (away []*turnedAway) {
	missed, last := n.timesMissed(), n.newestTimeAJobIsFor()
	if len(missed) == 0 {
		return nil
	}
	newest := missed[len(missed)-1]
	if away = n.passesOver(occurrence.Later(newest, last)); last.After(newest) {
		return away
	}
	what := occurrence.At(n.name, occurrence.OnEvent, newest)
	if why := n.letsGoOfItsTimes(); why != "" {
		return append(away, notRun(what, stoppedWaiting(n.wasTurnedOff(why))))
	}
	if def := n.whileOn(); def != nil {
		if late, stale := what.Stale(now, def.Config.Staleness); stale {
			away = append(away, itMissed(what, late))
		}
	}
	return away
}

func (n *automation) wasTurnedOff(off string) string {
	reason := "not run: " + off + " while it waited for its turn"
	if past := n.pastRate(); past != nil {
		reason += ", as " + past.String()
	}
	return reason
}

func (n *automation) passesOver(before time.Time) (away []*turnedAway) {
	if _, alone := n.standsAlone(); !alone {
		return nil
	}
	for _, at := range n.timesOwed(before.Add(-time.Nanosecond)) {
		if n.hasAJobFor(at) {
			break
		}
		away = append(away, wasPassedOver(occurrence.At(n.name, occurrence.OnEvent, at)))
	}
	return away
}

func (n *automation) ranBeforeWhatItsLogRemembers(ev occurrence.Observed) (ran bool, unread error) {
	if isThatNothingCame(ev) || ev.At.Before(occurrence.Later(n.g.streamLog(ev.Stream).Since(), time.Now().Add(-streams.SeenFor))) {
		unread = n.ranSince(ev.At, func(e *history.Entry) { ran = ran || e.IsFor(ev) })
	}
	return ran, unread
}

func isThatNothingCame(ev occurrence.Observed) bool { return ev.Type == occurrence.Missed }
