package engine

import (
	"errors"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const MostWait = dispatch.MaxPending

const cutByTheStop = "not run: the app stopped while it waited for its turn"

func (n *automation) awayWith(is owed, why string) (away []*turnedAway) {
	def := n.runnable()
	away = n.passesOver(is.times)
	for _, what := range is.each(n.name, def != nil && def.Config.Batch) {
		away = append(away, notRun(what, stoppedWaiting(nil, why)))
	}
	return away
}

func (n *automation) turnsAwayWhatWaits(why string) (some bool, err error) {
	for more := true; more && err == nil; {
		err = n.g.writer.apply(&changeOf[*runHistory]{n.history(), func(w state.Write, of *runHistory) error {
			var away []*turnedAway
			away, more = aFew(n.awayWith(n.owes(), why))
			some = some || len(away) > 0
			return of.turnsAwayEach(w, away)
		}})
	}
	return some, err
}

func (g *graph) letsGoOfEvents(w state.Write, why string, which func(occurrence.Observed) bool) error {
	var errs []error
	for n := range all[*automation](g) {
		waits := slices.DeleteFunc(n.eventsAskedFor(), func(ev occurrence.Observed) bool { return !which(ev) })
		errs = append(errs, n.history().turnsAwayEach(w, n.awayWith(owed{events: waits}, why)))
	}
	return errors.Join(errs...)
}

func (s *Stream) turnsAwayEachWaitingOnIt(w state.Write, g *graph) error {
	return g.letsGoOfEvents(w, "not run: the stream "+s.name+" was deleted while it waited for its turn", func(ev occurrence.Observed) bool { return ev.Stream == s.name })
}

type appStops struct{}

func (appStops) apply(w state.Write, g *graph) error {
	return g.letsGoOfEvents(w, cutByTheStop, func(occurrence.Observed) bool { return true })
}

func (g *graph) saysWhatTheStopCut() {
	if err := g.writer.apply(appStops{}); err != nil {
		logf("what waited as the app stopped can't all be put on record: %v", err)
	}
}
