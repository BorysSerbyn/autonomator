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
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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
	untaken    untakenStates
	refused    map[string]error
	unreadable map[string][]string
	writer     *writer
	disp       *dispatch.Dispatcher
	hooksNamed atomic.Pointer[hooksOf]
	status     *dispatch.Hook
	runner     atomic.Pointer[streams.Runner]
	stopsFor   func(newer error)
}

type hooksOf struct {
	things []statustree.Node
	named  map[string]*dispatch.Hook
}

type mcpServing interface {
	toServe() bool
	serve(ctx context.Context) error
}

type judgements interface {
	changes() <-chan struct{}
	lastTaken(now time.Time) occurrence.Observed
	appEventLines(ctx context.Context, cursor string, w io.Writer) error
}

type untakenStates interface {
	all() atomicfile.States
	holds(is atomicfile.States) error
	toldBy(says func(audience))
}

type writer struct {
	g       *graph
	mu      sync.Mutex
	changed chan struct{}
	heard   hears
	saying  sync.Mutex
	said    []change
}

type hears func(by context.Context, said []change) (heeded func(context.Context) error)

type audience int

const (
	anyone audience = iota
	itsOwn
	theStatusOnly
)

type change struct {
	part string
	to   audience
}
