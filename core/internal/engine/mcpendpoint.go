package engine

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const ConnectMCPSetting = "mcp.connect"

type ServeMCP func(ctx context.Context) (wait func(), err error)

type mcpEndpoint struct {
	kindless
	connects  *Hook
	missing   atomic.Pointer[string]
	cantServe atomic.Pointer[string]
}

func (g *graph) mcpEndpoint() *mcpEndpoint {
	n, _ := known(g, &mcpEndpoint{})
	return n
}

const readingMCPEndpoint = "check the MCP connection"

func (n *mcpEndpoint) reactIn(g *graph)  { n.connects = g.stateReactor("connect the MCP server", n) }
func (n *mcpEndpoint) ownHooks() []*Hook { return []*Hook{n.connects} }

func (*mcpEndpoint) Name() string  { return "MCP endpoint" }
func (n *mcpEndpoint) Key() string { return n.Name() }

func (n *mcpEndpoint) Problems() []problem.Problem {
	out := failedRun(n.connects, problem.Attention)
	for i := range out {
		out[i].Fix = said.T(said.Cmd("mcp", "connect"))
	}
	if why := n.cantServe.Load(); why != nil {
		out = append(out, problem.Problem{What: said.T("can't serve MCP: " + *why), Severity: problem.Error,
			Fix: said.T("fix what it says, then restart the daemon: `", said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`")})
	}
	return out
}

func (n *mcpEndpoint) serve(ctx context.Context, serve []ServeMCP) (wait func()) {
	var waits []func()
	for _, start := range serve {
		w, err := start(ctx)
		if err != nil {
			logf("can't serve MCP: %v", err)
			why := err.Error()
			n.cantServe.Store(&why)
			continue
		}
		waits = append(waits, w)
	}
	return func() {
		for _, w := range waits {
			w()
		}
	}
}

func readMCPEndpoint(ctx context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	why, err := a.mcpMissing(ctx)
	if err != nil {
		return nil, err
	}
	return []Mutation{&mcpEndpointRead{Missing: why}}, nil
}

type mcpEndpointRead struct{ Missing string }

func (c *mcpEndpointRead) apply(g *graph) error {
	g.mcpEndpoint().missing.Store(&c.Missing)
	return nil
}

func (c *mcpEndpointRead) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.mcpEndpoint()}
}

func (c *mcpEndpointRead) unchanged(g *graph) bool {
	was := g.mcpEndpoint().missing.Load()
	return was != nil && *was == c.Missing
}

func (n *mcpEndpoint) react(ctx context.Context, a *App) error {
	if why := n.missing.Load(); why == nil || *why == "" {
		return nil
	}
	_, _, err := a.ConnectMCP(ctx)
	return err
}

func (a *App) mcpMissing(ctx context.Context) (string, error) {
	vals, err := a.Settings()
	if err != nil || !vals.Bool(ConnectMCPSetting) {
		return "", err
	}
	if def, err := config.DefaultPath(); err != nil || def != a.Layout.Config() {
		return "", nil
	}
	b, err := a.Backend()
	if err != nil {
		return "", err
	}
	c, ok := b.MCP()
	if !ok {
		return "", nil
	}
	want, err := a.mcpRegistration()
	if errors.Is(err, mcp.ErrNeverServed) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return c.Check(ctx, want)
}
