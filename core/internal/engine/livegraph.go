package engine

import (
	"context"
	"io"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
)

type graph struct {
	app        *App
	judged     judgements
	mcp        mcpServing
	saving     sync.Mutex
	node       *appNode
	mu         sync.Mutex
	gathering  atomic.Bool
	things     atomicfile.States
	refused    map[string]error
	unreadable map[string][]string
	loop       *loop
}

type mcpServing interface {
	toServe() bool
	serve(ctx context.Context) error
}

type judgements interface {
	changes() <-chan struct{}
	untold(reporter string) []reporters.Change
	statusLines(ctx context.Context, cursor string, w io.Writer) error
	appEventLines(ctx context.Context, cursor string, w io.Writer) error
}

type loop struct {
	g           *graph
	mu          sync.Mutex
	afterChange func(changed []string, judge bool) (ran func(context.Context) error)
	told        func(ctx context.Context) error
	running     func(ctx context.Context, hooks ...*Hook) error
	acting      func(ctx context.Context, x any, log io.Writer) (any, error)
}

func newGraph() *graph {
	g := &graph{node: &appNode{}, things: atomicfile.States{}}
	g.node.g, g.node.parts = g, g.parts()
	g.node.tend(g)
	g.loop = &loop{g: g}
	return g
}
