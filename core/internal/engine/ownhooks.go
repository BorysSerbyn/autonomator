package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type hookOwner interface {
	statustree.Node
	ownHooks() []*Hook
}

type stateReacting interface {
	statustree.Node
	react(ctx context.Context, a *App) error
}

type reactsToItsState interface {
	stateReacting
	reactIn(g *graph)
}

func (g *graph) stateReactor(name string, of stateReacting) *Hook {
	return newHook(name, onStream(changesTo(of.Key())), func(ctx context.Context, _ dispatch.Due, _ func(Changes) error) error { return of.react(ctx, g.app) })
}

func changesTo(key string) string { return "changes to " + key }

func deliveryTo(owner hookOwner) Delivery {
	if d, ok := owner.(delivering); ok {
		return d.delivery()
	}
	return Delivery{Staleness: dispatch.NeverStale, Batch: true, Newest: true}
}
