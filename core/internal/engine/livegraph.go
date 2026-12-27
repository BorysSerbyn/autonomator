package engine

import (
	"context"
	"io"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
)

type graph struct {
	app        *App
	judged     judgements
	mcp        mcpServing
	saving     sync.Mutex
	exists     existing.Things
	mu         sync.Mutex
	gathering  atomic.Bool
	things     atomicfile.States
	refused    map[string]error
	unreadable map[string][]string
	writer     *writer
}

type mcpServing interface {
	toServe() bool
	serve(ctx context.Context) error
}

type judgements interface {
	changes() <-chan struct{}
	appEventLines(ctx context.Context, cursor string, w io.Writer) error
}

type writer struct {
	g           *graph
	mu          sync.Mutex
	changed     chan struct{}
	says        func(changed []string, shown bool) (heeded func(context.Context) error)
	afterChange func(changed []string, judge bool) (ran func(context.Context) error)
	running     func(ctx context.Context, dues []dispatch.Due) error
}

func newGraph() *graph {
	g := &graph{things: atomicfile.States{}}
	g.writer = &writer{g: g, changed: make(chan struct{})}
	return g
}
