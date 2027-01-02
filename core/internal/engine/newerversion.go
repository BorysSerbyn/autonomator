package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

func (n *dataFolder) readConvertedBy(_ context.Context, _ sequencer.Fired) (ownChange[*dataFolder], error) {
	newer := n.g.app.Layout.migratedByNewer()
	return func(w state.Write, n *dataFolder) error {
		if newer == nil {
			n.newer.Store(w, nil)
			return nil
		}
		return n.newer.Holds(w, newer)
	}, nil
}

var errConvertsNow = errors.New("what an earlier version left can be converted now")

func (n *dataFolder) stopToStartAgain() toOutside {
	var why error
	if newer := n.newer.Load(); newer != nil {
		why = *newer
	} else if n.canGoOn.Load() != nil {
		why = errConvertsNow
	}
	if why == nil {
		return toOutside{}
	}
	return doing(func(context.Context) error { n.g.stopsFor(why); return nil })
}
