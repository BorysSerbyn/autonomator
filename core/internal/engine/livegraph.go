package engine

import (
	"context"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/state"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
)

type graph struct {
	app           *App
	watching      *followed[*pushedStatus, StatusQuery, *encodedStatus]
	evaluating    *followed[*pushedStatus, StatusQuery, *encodedStatus]
	atWork        *followed[*pushedStatus, StatusQuery, *encodedStatus]
	notifications *followed[*gathered, notifications.Which, *notifications.File]
	followables   map[string]followable
	ends          []end
	mcp           ServeMCP
	saving        sync.Mutex
	exists        existing.Things
	untaken       untakenStates
	state         *state.State
	writer        *writer
	listsMoved    map[sequencer.Hook]bool
	maySayOther   map[statustree.Node]bool
	sequencer     *sequencer.Sequencer
	disp          *dispatch.Dispatcher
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
	isStateOf(thing, called string, moved func(streams ...string))
}

type writer struct{ g *graph }
