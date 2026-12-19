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

const mcpConnectionKey = "mcp connection"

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
	n.connects = newReactor("connect the MCP server", readingMCPConnection, task(n.connect))
	return n
}

func (*mcpConnection) Name() string             { return mcpConnectionKey }
func (*mcpConnection) Key() string              { return mcpConnectionKey }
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
	if err == nil {
		n.missing.Store(&why)
	}
	return err
}

func (n *mcpConnection) connect(ctx context.Context, a *App) error {
	if why := n.missing.Load(); why == nil || *why == "" {
		return nil
	}
	if _, _, err := a.ConnectMCP(ctx); err != nil {
		return err
	}
	if err := n.read(ctx, a); err != nil {
		return err
	}
	if why := *n.missing.Load(); why != "" {
		return errors.New(why)
	}
	return nil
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
