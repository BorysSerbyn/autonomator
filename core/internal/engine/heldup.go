package engine

import (
	"errors"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const cutByTheStop = "not run: the app stopped while it waited for its turn"

const (
	MostWait      = dispatch.MaxPending
	mostHeldUp    = 1000
	whatItHoldsUp = "held"
)

func (n *automation) holdsUp(w state.Write, why occurrence.Actual) error {
	held := slices.Clone(n.history().heldUp())
	for _, ev := range n.stillOwed(why).Observed() {
		if !isThatNothingCame(ev) && !slices.ContainsFunc(held, ev.Is) {
			held = append(held, ev)
		}
	}
	slices.SortStableFunc(held, func(x, y occurrence.Observed) int { return x.Heard.Compare(y.Heard) })
	n.history().held.Store(w, &held)
	tooMany := held[:max(0, len(held)-mostHeldUp)]
	for _, ev := range tooMany {
		if err := n.history().turnsAway(w, notRun(occurrence.Of(n.name, occurrence.OnEvent, ev), oneTooMany(mostHeldUp, "events"))); err != nil {
			return err
		}
	}
	return nil
}

func (g *graph) letsGoOfWhatWaits(w state.Write, why string, stays func(occurrence.Observed) bool) error {
	var errs []error
	for n := range all[*automation](g) {
		def := n.runnable()
		waits := owed{events: slices.DeleteFunc(n.owes().events, func(ev occurrence.Observed) bool { return isThatNothingCame(ev) || stays(ev) })}
		for _, what := range waits.each(n.name, def != nil && def.Config.Batch) {
			errs = append(errs, n.history().turnsAway(w, notRun(what, stoppedWaiting(nil, why))))
		}
	}
	return errors.Join(errs...)
}

func (s *Stream) turnsAwayEachWaitingOnIt(w state.Write, g *graph) error {
	return g.letsGoOfWhatWaits(w, "not run: the stream "+s.name+" was deleted while it waited for its turn", func(ev occurrence.Observed) bool { return ev.Stream != s.name })
}

type appStops struct{}

func (appStops) apply(w state.Write, g *graph) error {
	return g.letsGoOfWhatWaits(w, cutByTheStop, func(occurrence.Observed) bool { return false })
}

func (g *graph) saysWhatTheStopCut() {
	if err := g.writer.apply(appStops{}); err != nil {
		logf("what waited as the app stopped can't all be put on record: %v", err)
	}
}
