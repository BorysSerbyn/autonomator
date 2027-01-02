package engine

import (
	"context"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func (n *automation) openGaps(now time.Time) []openGap { return n.openGapsAs(n.toldOfGaps(), now) }

func (n *automation) openGapsAs(told toldOfGaps, now time.Time) []openGap {
	c, alone := n.standsAlone()
	if !alone {
		return nil
	}
	return told.open(n.history().itsGaps(), now.Add(-c.CatchUpWindow))
}

func (n *automation) gapsShown(now time.Time) []runstatus.Gap { return shownAll(n.openGaps(now)) }

func shownAll(open []openGap) []runstatus.Gap {
	shown := make([]runstatus.Gap, 0, len(open))
	for _, gap := range open {
		shown = append(shown, gap.shown())
	}
	return shown
}

func (n *automation) catchingUp() *runstatus.CatchingUp {
	return n.toldOfGaps().catchingUp(n.history().itsGaps(), n.openGaps(time.Now()))
}

func (n *automation) toCatchUpOn() []openGap {
	return n.toldOfGaps().toCatchUpOn(n.history().itsGaps(), n.openGaps(time.Now()))
}

func (n *automation) settlesItsGaps(context.Context, *App, tryAgain) (ownChange[*automation], error) {
	if !n.history().knowsItsGaps() || evaluating.Same(n.toldOfGaps(), n.toldNow()) && !n.isCaughtUp() {
		return nil, nil
	}
	return func(w state.Write, n *automation) error {
		if n.isCaughtUp() {
			return n.endsCatchUp(w, false)
		}
		return n.told.Holds(w, n.toldNow())
	}, nil
}

func (n *automation) toldNow() toldOfGaps { return n.toldOfGaps().onceKnown(n.history().itsGaps()) }

func (n *automation) isCaughtUp() bool {
	c := n.catchingUp()
	return c != nil && (c.Left == 0 || n.TakenIn() && n.runnable() == nil)
}

func (n *automation) endsCatchUp(w state.Write, stopped bool) error {
	was := n.catchingUp()
	if was == nil {
		return nil
	}
	told := n.toldNow()
	told.CatchUp = nil
	n.told.Store(w, &told)
	return n.caughtUp.Holds(w, caughtUp{*was, stopped, time.Now()})
}

func (n *automation) catchesUp() bool { return n.toldOfGaps().CatchUp != nil }

func (n *automation) toldOfGaps() toldOfGaps {
	if told := n.told.Load(); told != nil {
		return *told
	}
	return toldOfGaps{}
}

func (n *automation) needsItsHistoryFrom(now time.Time) (since time.Time) {
	earliest := func(at time.Time) {
		if since.IsZero() || at.Before(since) {
			since = at
		}
	}
	if def := n.runnable(); def != nil && def.Config.gapWindow() != 0 {
		earliest(n.toldOfGaps().since(now.Add(-def.Config.gapWindow())))
		for _, gap := range n.openGaps(now) {
			if _, id, ran := strings.Cut(gap.First, "/"); ran {
				began, _ := archive.Stamped(id)
				earliest(began)
			}
		}
	}
	if def := n.runnable(); def != nil && def.Config.Expect.Set() {
		earliest(now.Add(-max(streams.SeenFor, def.Config.Expect.LooksBack())))
	}
	return since
}
