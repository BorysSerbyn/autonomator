package engine

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const ConnectMCPSetting = "mcp.connect"

type ServeMCP func(ctx context.Context) (wait func(), err error)

type mcpEndpoint struct {
	appsOwn
	missing   atomic.Pointer[string]
	cantServe atomic.Pointer[string]
}

func (g *graph) mcpEndpoint() *mcpEndpoint {
	n, _ := known(g, newMCPEndpoint())
	return n
}

const readingMCPEndpoint = "check the MCP connection"

func newMCPEndpoint() *mcpEndpoint {
	n := &mcpEndpoint{}
	n.hook = newStateReactor("connect the MCP server", n)
	return n
}

func (*mcpEndpoint) Name() string         { return "MCP endpoint" }
func (*mcpEndpoint) Kind() runstatus.Kind { return runstatus.Kindless }

func (n *mcpEndpoint) Problems() []problem.Problem {
	out := n.appsOwn.Problems()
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

func (n *mcpEndpoint) read(ctx context.Context, a *App) error {
	why, err := a.mcpMissing(ctx)
	if err != nil {
		return err
	}
	return a.change(&mcpEndpointRead{Missing: why})
}

type mcpEndpointRead struct{ Missing string }

func (c *mcpEndpointRead) Apply(g *graph) error {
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

func (n *mcpEndpoint) react(ctx context.Context, a *App) (bool, error) {
	if why := n.missing.Load(); why == nil || *why == "" {
		return n.hook.failed(), nil
	}
	_, _, err := a.ConnectMCP(ctx)
	return true, err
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
