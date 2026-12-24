package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
)

const ConnectMCPSetting = "mcp.connect"

type ServeMCP func(ctx context.Context) (wait func(), err error)

type mcpEndpoint struct {
	leafOfTheApp
	elements
	missing atomic.Pointer[stamped[string]]
	server  *Hook
}

func (g *graph) mcpEndpoint() *mcpEndpoint {
	n, _ := known(g, &mcpEndpoint{})
	return n
}

func (*mcpEndpoint) Name() string  { return "MCP endpoint" }
func (n *mcpEndpoint) Key() string { return n.Name() }

func (*mcpEndpoint) Verdict() statustree.Verdict { return statustree.JudgesNothing }

type mcpServer struct {
	start ServeMCP
	ctx   context.Context
	stop  context.CancelFunc
	mu    sync.Mutex
	ended func()
}

func newMCPServer(ctx context.Context, start ServeMCP) *mcpServer {
	s := &mcpServer{start: start}
	s.ctx, s.stop = context.WithCancel(ctx)
	return s
}

func (s *mcpServer) toServe() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.start != nil && s.ended == nil
}

func (s *mcpServer) serve(context.Context) error {
	ended, err := s.start(s.ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = ended
	return nil
}

func (s *mcpServer) close() {
	s.stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended != nil {
		s.ended()
	}
}

var serveMCPAgain = time.Minute

func (*mcpEndpoint) serve(a *App) task {
	if s := a.graph.mcp; s != nil && s.toServe() {
		return task{do: s.serve}
	}
	return task{}
}

const mcpEndpointEvery = 5 * time.Minute

func readMCPEndpoint(ctx context.Context, a *App, d dispatch.Due) (ownChange[*mcpEndpoint], error) {
	n, now := a.graph.mcpEndpoint(), time.Now()
	check, readFor, err := a.mcpCheck()
	if err != nil || !byHand(d) && !n.missing.Load().due(now, mcpEndpointEvery, readFor) {
		return nil, err
	}
	why, err := check(ctx)
	if err != nil {
		return nil, err
	}
	return func(n *mcpEndpoint) (bool, error) { return restamps(&n.missing, why, readFor, now), nil }, nil
}

func (n *mcpEndpoint) connect(a *App) task {
	if why := n.missing.Load(); why == nil || why.Value == "" {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		_, _, err := a.ConnectMCP(ctx)
		return err
	}}
}

func (a *App) mcpCheck() (check func(context.Context) (string, error), readFor string, err error) {
	nothing := func(context.Context) (string, error) { return "", nil }
	if !a.Settings().Bool(ConnectMCPSetting) {
		return nothing, "", nil
	}
	if !a.Layout.AtUsualPath() {
		return nothing, "", nil
	}
	b, err := a.Backend()
	if err != nil {
		return nothing, "", err
	}
	c, ok := b.MCP()
	if !ok {
		return nothing, "", nil
	}
	want, err := a.mcpRegistration()
	if errors.Is(err, mcp.ErrNeverServed) {
		return nothing, "", nil
	}
	if err != nil {
		return nothing, "", err
	}
	return func(ctx context.Context) (string, error) { return c.Check(ctx, want) }, fmt.Sprintf("%s %+v", b.Name(), want), nil
}
