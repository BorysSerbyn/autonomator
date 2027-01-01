package engine

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type graph struct {
	app           *App
	watching      *followed[*pushedStatus, StatusQuery, *encodedStatus]
	evaluating    *followed[*pushedStatus, StatusQuery, *encodedStatus]
	atWork        *followed[*pushedStatus, StatusQuery, *encodedStatus]
	lastChange    *followed[lastChanged, struct{}, lastChanged]
	jobChanges    atomic.Int64
	notifications *followed[*gathered, notifications.Which, *notifications.File]
	followables   map[string]followable
	ends          []end
	mcp           ServeMCP
	saving        sync.Mutex
	exists        existing.Things
	untaken       untakenStates
	writer        *writer
	loop          *mainloop.Loop
	disp          *dispatch.Dispatcher
	runner        atomic.Pointer[streams.Runner]
	stopsFor      func(why error)
}

type ServeMCP func(ctx context.Context, servesAt func(url string)) error

type end struct {
	word           string
	shows, reached evaluating.Heard
	shown          func() any
}

type untakenStates interface {
	all() atomicfile.States
	holds(is atomicfile.States) error
	toldBy(piece string, says func(change))
}

type writer struct {
	g         *graph
	mu        sync.Mutex
	waiting   atomic.Int32
	noneWaits *sync.Cond
	changed   chan struct{}
	heard     hears
	saying    sync.Mutex
	said      []change
}

type hears func(by context.Context, said []change, awaited bool) (heeded func(context.Context) error)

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
