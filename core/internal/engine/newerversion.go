package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
)

func readConvertedBy(_ context.Context, a *App, _ mainloop.Fired) (ownChange[*dataFolder], error) {
	newer := a.Layout.migratedByNewer()
	return func(n *dataFolder) error {
		if newer == nil {
			n.newer.Store(nil)
			return nil
		}
		return n.newer.holds(newer)
	}, nil
}

func (n *dataFolder) stopForTheNewer(a *App) toOutside {
	newer := n.newer.Load()
	if newer == nil {
		return toOutside{}
	}
	return doing(func(context.Context) error { a.graph.stopsFor(*newer); return nil })
}
