package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type graph struct {
	app           *App
	watching      *followed[*pushedStatus, StatusQuery, *encodedStatus]
	evaluating    *followed[*pushedStatus, StatusQuery, *encodedStatus]
	lastChange    *followed[time.Time, struct{}, time.Time]
	notifications *followed[*gathered, notifications.Which, *notifications.File]
	followables   map[string]followable
	ends          []end
	underWay      passing.UnderWay
	mcp           mcpServing
	saving        sync.Mutex
	exists        existing.Things
	mu            sync.Mutex
	untaken       untakenStates
	refused       map[string]error
	unreadable    map[string][]string
	writer        *writer
	disp          *dispatch.Dispatcher
	hooksNamed    atomic.Pointer[hooksOf]
	runner        atomic.Pointer[streams.Runner]
	stopsFor      func(newer error)
}

type end struct {
	word           string
	shows, reached evaluating.Heard
	shown          func() any
}

type hooksOf struct {
	things []statustree.Node
	named  map[string]*dispatch.Hook
}

type mcpServing interface {
	toServe() bool
	serve(ctx context.Context) error
}

type untakenStates interface {
	all() atomicfile.States
	holds(is atomicfile.States) error
	toldBy(piece string, says func(change))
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
	whoeverNamesIt
)

type change struct {
	piece string
	to    audience
}
