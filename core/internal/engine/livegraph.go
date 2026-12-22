package engine

import (
	"context"
	"io"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type graph struct {
	app         *App
	ownRuns     []streams.Run
	mu          sync.Mutex
	kept        map[string]statustree.Node
	installed   map[string]bool
	installing  map[string]bool
	components  []statustree.Node
	sensed      atomic.Bool
	things      atomicfile.States
	saved       atomicfile.States
	unconverted error
	refused     map[string]error
	unreadable  map[string][]string
	loop        *loop
}

type loop struct {
	g           *graph
	mu          sync.Mutex
	afterChange func(changed []string, judge bool) (ran func(context.Context) error)
	told        func(ctx context.Context) error
	acting      func(ctx context.Context, x any, log io.Writer) (any, error)
}

func newGraph() *graph {
	g := &graph{kept: map[string]statustree.Node{}, installed: map[string]bool{}, saved: atomicfile.States{}, things: atomicfile.States{}}
	g.loop = &loop{g: g}
	return g
}
