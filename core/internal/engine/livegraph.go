package engine

import (
	"context"
	"io"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type graph struct {
	app        *App
	judged     judgements
	mcp        mcpServing
	saving     sync.Mutex
	mu         sync.Mutex
	kept       map[string]statustree.Node
	installed  map[string]bool
	installing map[string]bool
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
	acting      func(ctx context.Context, x any, log io.Writer) (any, error)
}

func newGraph() *graph {
	g := &graph{kept: map[string]statustree.Node{}, installed: map[string]bool{}, things: atomicfile.States{}}
	g.loop = &loop{g: g}
	return g
}
