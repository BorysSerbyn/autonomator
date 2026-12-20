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
	t := onStream(changesTo(of.Key()))
	t.Newest = true
	return newHook(name, t, func(ctx context.Context, _ dispatch.Due, _ func(Changes) error) error { return of.react(ctx, g.app) }, false)
}

func changesTo(key string) string { return "changes to " + key }
