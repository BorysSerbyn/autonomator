package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
)

func newGraph() *graph {
	g := &graph{things: atomicfile.States{}, stopsFor: func(error) {}}
	g.writer = &writer{g: g, changed: make(chan struct{})}
	g.disp = &dispatch.Dispatcher{Hook: g.named, Gone: g.notThere, Hangs: g.hangs}
	return g
}
