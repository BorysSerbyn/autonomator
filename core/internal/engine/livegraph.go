package engine

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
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
	disp       *dispatch.Dispatcher
	hooksNamed atomic.Pointer[hooksOf]
	status     *dispatch.Hook
	runner     atomic.Pointer[streams.Runner]
	stopsFor   func(newer error)
}

type mcpServing interface {
	toServe() bool
	serve(ctx context.Context) error
}

type judgements interface {
	changes() <-chan struct{}
	lastTaken(now time.Time) push
	appEventLines(ctx context.Context, cursor string, w io.Writer) error
}

type writer struct {
	g       *graph
	mu      sync.Mutex
	changed chan struct{}
	heard   func(said []change) (heeded func(context.Context) error)
	saying  sync.Mutex
	said    []change
}

func newGraph() *graph {
	g := &graph{things: atomicfile.States{}, stopsFor: func(error) {}}
	g.writer = &writer{g: g, changed: make(chan struct{})}
	g.disp = &dispatch.Dispatcher{Hook: g.named, Admits: g.admits, Gone: g.notThere, Full: g.tooMany, Queued: g.queued, Hangs: g.hangs}
	return g
}
