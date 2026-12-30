package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

const ConnectMCPSetting = "mcp.connect"

type ServeMCP func(ctx context.Context) (wait func(), err error)

type mcpEndpoint struct {
	leafOfTheApp
	tending
	missing value[stamped[string]]
	server  *Actuator
}

func (g *graph) mcpEndpoint() *mcpEndpoint { return known(g, &mcpEndpoint{}) }

func (*mcpEndpoint) Name() string  { return "MCP endpoint" }
func (n *mcpEndpoint) Key() string { return n.Name() }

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

func readMCPEndpoint(ctx context.Context, a *App, j dispatch.Job) (ownChange[*mcpEndpoint], error) {
	n, now := a.graph.mcpEndpoint(), time.Now()
	check, readFor, err := a.mcpCheck()
	if err != nil || !byHand(j) && !n.missing.Load().due(now, mcpEndpointEvery, readFor) {
		return nil, err
	}
	why, err := check(ctx)
	if err != nil {
		return nil, err
	}
	return func(n *mcpEndpoint) error { return n.missing.holds(stamped[string]{why, readFor, now}) }, nil
}

func (n *mcpEndpoint) connect(a *App) task {
	if why := n.missing.Load(); why == nil || why.Value == "" {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		want, err := a.Layout.mcpRegistration()
		if err == nil {
			_, err = registry.ConnectMCP(ctx, a.connectsItself(), want)
		}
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
	to := a.connectsItself()
	if len(to) == 0 {
		return nothing, "", nil
	}
	want, err := a.Layout.mcpRegistration()
	if errors.Is(err, mcp.ErrNeverServed) {
		return nothing, "", nil
	}
	if err != nil {
		return nothing, "", err
	}
	var names []string
	for _, b := range to {
		names = append(names, b.Name())
	}
	return func(ctx context.Context) (why string, err error) {
		for _, b := range to {
			if c, connects := b.MCP(); connects && why == "" && err == nil {
				why, err = c.Check(ctx, want)
			}
		}
		return why, err
	}, fmt.Sprintf("%v %+v", names, want), nil
}

func (a *App) connectsItself() (to []llm.Backend) {
	for _, b := range registry.All(a.LLMEnv()) {
		if n := a.graph.provider(b.Name()); n != nil && n.present() && n.enabled() {
			to = append(to, b)
		}
	}
	return to
}

func (o *CommandsOwn) ConnectMCP(ctx context.Context) (llm.MCPRegistration, []registry.Connected, error) {
	defer o.asksToCheck(&mcpEndpoint{})
	return o.Layout.connectMCP(ctx)
}

func (l Layout) connectMCP(ctx context.Context) (want llm.MCPRegistration, connected []registry.Connected, err error) {
	if want, err = l.mcpRegistration(); err != nil {
		return want, nil, err
	}
	connected, err = registry.ConnectMCP(ctx, registry.All(l.agentCLIs()), want)
	return want, connected, err
}

func (l Layout) mcpRegistration() (llm.MCPRegistration, error) {
	e, err := mcp.ReadEndpoint(l.MCPEndpoint())
	if errors.Is(err, mcp.ErrNeverServed) {
		return llm.MCPRegistration{}, fmt.Errorf("%w, so there's nothing to connect to yet: start it with `%s login-items start`", err, product.Command)
	}
	if err != nil {
		return llm.MCPRegistration{}, err
	}
	return llm.AppMCPServer(e.URL, l.Config())
}
