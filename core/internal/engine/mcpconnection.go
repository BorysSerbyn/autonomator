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
	missing  atomic.Pointer[string]
	connects *Hook
}

func (g *graph) mcpConnection() *mcpConnection {
	n, _ := known(g, newMCPConnection())
	return n
}

const readingMCPConnection = "check the MCP connection"

func newMCPConnection() *mcpConnection {
	n := &mcpConnection{}
	n.connects = newStateReactor("connect the MCP server", n, n.connect)
	return n
}

func (*mcpConnection) Name() string             { return "" }
func (*mcpConnection) Kind() runstatus.Kind     { return runstatus.KindMCPConnection }
func (*mcpConnection) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (*mcpConnection) Below() []statustree.Node { return nil }
func (*mcpConnection) Notifies() bool           { return false }
func (n *mcpConnection) ownHooks() []*Hook      { return []*Hook{n.connects} }

func (n *mcpConnection) Problems() []problem.Problem {
	out := failedRun(n.connects, problem.Attention)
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

func (n *mcpConnection) connect(ctx context.Context, a *App) (bool, error) {
	if why := n.missing.Load(); why == nil || *why == "" {
		return false, nil
	}
	if _, _, err := a.ConnectMCP(ctx); err != nil {
		return true, err
	}
	why, err := a.mcpMissing(ctx)
	if err == nil && why != "" {
		err = errors.New(why)
	}
	if err != nil {
		return true, err
	}
	return true, a.change(&mcpConnectionRead{})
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
