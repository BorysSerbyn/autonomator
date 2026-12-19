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

type mcpConnection struct {
	appsOwn
	missing atomic.Pointer[string]
}

func (g *graph) mcpConnection() *mcpConnection {
	n, _ := known(g, newMCPConnection())
	return n
}

const readingMCPConnection = "check the MCP connection"

func newMCPConnection() *mcpConnection {
	n := &mcpConnection{}
	n.hook = newStateReactor("connect the MCP server", n)
	return n
}

func (*mcpConnection) Name() string         { return "MCP endpoint" }
func (*mcpConnection) Kind() runstatus.Kind { return runstatus.Kindless }

func (n *mcpConnection) Problems() []problem.Problem {
	out := n.appsOwn.Problems()
	for i := range out {
		out[i].Fix = said.T(said.Cmd("mcp", "connect"))
	}
	return out
}

func (n *mcpConnection) read(ctx context.Context, a *App) error {
	why, err := a.mcpMissing(ctx)
	if err != nil {
		return err
	}
	return a.change(&mcpConnectionRead{Missing: why})
}

type mcpConnectionRead struct{ Missing string }

func (c *mcpConnectionRead) Apply(g *graph) error {
	g.mcpConnection().missing.Store(&c.Missing)
	return nil
}

func (c *mcpConnectionRead) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.mcpConnection()}
}

func (c *mcpConnectionRead) unchanged(g *graph) bool {
	was := g.mcpConnection().missing.Load()
	return was != nil && *was == c.Missing
}

func (n *mcpConnection) react(ctx context.Context, a *App) (bool, error) {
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
