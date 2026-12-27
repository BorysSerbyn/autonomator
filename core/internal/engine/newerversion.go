package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
)

func readConvertedBy(_ context.Context, a *App, _ dispatch.Job) (ownChange[*dataFolder], error) {
	newer := a.Layout.migratedByNewer()
	return func(n *dataFolder) error {
		if newer == nil {
			n.newer.Store(nil)
			return nil
		}
		return n.newer.holds(newer)
	}, nil
}

func (n *dataFolder) convertedByNewer() bool { return n.newer.Load() != nil }

func (n *dataFolder) stopForTheNewer(a *App) task {
	newer := n.newer.Load()
	if newer == nil {
		return task{}
	}
	return task{do: func(context.Context) error { a.graph.stopsFor(*newer); return nil }}
}
