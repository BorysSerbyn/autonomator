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

type ServeMCP func(ctx context.Context) (MCPServed, error)

type MCPServed struct {
	URL   string
	Ended <-chan struct{}
}

type mcpEndpoint struct {
	leafOfTheApp
	tending
	servedAt value[string]
	missing  value[stamped[string]]
	server   *Actuator
	seer     *Sensor
}

func (g *graph) mcpEndpoint() *mcpEndpoint { return known(g, &mcpEndpoint{}) }

func (*mcpEndpoint) Name() string  { return "MCP endpoint" }
func (n *mcpEndpoint) Key() string { return n.Name() }

type mcpServer struct {
	start ServeMCP
	ctx   context.Context
	stop  context.CancelFunc
	mu    sync.Mutex
	now   MCPServed
}

func newMCPServer(ctx context.Context, start ServeMCP) *mcpServer {
	s := &mcpServer{start: start}
	s.ctx, s.stop = context.WithCancel(ctx)
	return s
}

func (s *mcpServer) servesAt() (url string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.now.Ended:
		return ""
	default:
		return s.now.URL
	}
}

func (s *mcpServer) serve() error {
	now, err := s.start(s.ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
	return nil
}

func (s *mcpServer) close() {
	s.stop()
	s.mu.Lock()
	ended := s.now.Ended
	s.mu.Unlock()
	if ended != nil {
		<-ended
	}
}

var serveMCPAgain = time.Minute

func (n *mcpEndpoint) serve(a *App) task {
	s := a.graph.mcp
	if s == nil || s.servesAt() != "" {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		if err := s.serve(); err != nil {
			return err
		}
		return a.graph.run(ctx, n.seer)
	}}
}

func seeWhereMCPIsServed(_ context.Context, a *App, _ dispatch.Job) (ownChange[*mcpEndpoint], error) {
	at := ""
	if s := a.graph.mcp; s != nil {
		at = s.servesAt()
	}
	return func(n *mcpEndpoint) error { return n.servedAt.holds(at) }, nil
}

const mcpEndpointEvery = 5 * time.Minute

func readMCPEndpoint(ctx context.Context, a *App, j dispatch.Job) (ownChange[*mcpEndpoint], error) {
	n, now := a.graph.mcpEndpoint(), time.Now()
	check, readFor, err := n.itsCheck(a)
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
		want, served, err := n.registration(a)
		if err != nil || !served {
			return err
		}
		_, err = registry.ConnectMCP(ctx, a.LLMEnv(), want)
		return err
	}}
}

func (n *mcpEndpoint) registration(a *App) (want llm.MCPRegistration, served bool, err error) {
	at := n.servedAt.Load()
	if at == nil || *at == "" {
		return want, false, nil
	}
	want, err = llm.AppMCPServer(*at, a.Layout.Config())
	return want, err == nil, err
}

func (n *mcpEndpoint) itsCheck(a *App) (check func(context.Context) (string, error), readFor string, err error) {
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
	want, served, err := n.registration(a)
	if err != nil || !served {
		return nothing, "", err
	}
	return func(ctx context.Context) (string, error) { return c.Problem(ctx, want) }, fmt.Sprintf("%s %+v", b.Name(), want), nil
}

func (o *CommandsOwn) ConnectMCP(ctx context.Context) (llm.MCPRegistration, []registry.Connected, error) {
	defer o.asksToCheck(&mcpEndpoint{})
	want, err := o.Layout.mcpRegistration()
	if err != nil {
		return want, nil, err
	}
	connected, err := registry.ConnectMCP(ctx, o.Layout.agentCLIs(), want)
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
