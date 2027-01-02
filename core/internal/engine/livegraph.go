package engine

import (
	"context"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type graph struct {
	*looper.Loop
	app           *App
	watching      *followed[*pushedStatus, StatusQuery, *encodedStatus]
	evaluating    *followed[*pushedStatus, StatusQuery, *encodedStatus]
	atWork        *followed[*pushedStatus, StatusQuery, *encodedStatus]
	notifications *followed[*gathered, notifications.Which, *notifications.File]
	followables   map[string]followable
	ends          []end
	mcp           ServeMCP
	saving        sync.Mutex
	untaken       untakenStates
	disp          *looper.Dispatcher[occurrence.Actual, history.Entry]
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
	Holds(w looper.Write, is atomicfile.States) error
}
