package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
)

func readConvertedBy(_ context.Context, a *App, _ sequencer.Fired) (ownChange[*dataFolder], error) {
	newer := a.Layout.migratedByNewer()
	return func(n *dataFolder) error {
		if newer == nil {
			n.newer.Store(nil)
			return nil
		}
		return n.newer.holds(newer)
	}, nil
}

var errConvertsNow = errors.New("what an earlier version left can be converted now")

func (n *dataFolder) stopToStartAgain(a *App) toOutside {
	var why error
	if newer := n.newer.Load(); newer != nil {
		why = *newer
	} else if n.canGoOn.Load() != nil {
		why = errConvertsNow
	}
	if why == nil {
		return toOutside{}
	}
	return doing(func(context.Context) error { a.graph.stopsFor(why); return nil })
}
