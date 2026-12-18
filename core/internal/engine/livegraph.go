package engine

import (
	"context"
	"io"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type Node interface {
	problem.Thing
	Key() string
	Problems() []problem.Problem
	Below() []Node
}

type graph struct {
	on          atomic.Pointer[App]
	loading     sync.Mutex
	judging     sync.Mutex
	mu          sync.Mutex
	kept        map[string]Node
	installed   map[string]bool
	installing  map[string]bool
	regather    atomic.Bool
	appClaims   sync.Map
	saved       atomicfile.States
	written     []byte
	afterChange func()
	told        func(ctx context.Context) error
	acting      func(ctx context.Context, x any, log io.Writer) (any, error)
	streams     atomic.Pointer[streams.Runner]
}

func (g *graph) current() *App { return g.on.Load() }

func newGraph() *graph {
	return &graph{kept: map[string]Node{}, installed: map[string]bool{}}
}
