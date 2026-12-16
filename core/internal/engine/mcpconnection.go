package engine

import (
	"context"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const mcpConnectionKey = "mcp connection"

const ConnectMCPSetting = "mcp.connect"

type mcpConnection struct {
	unconnected atomic.Pointer[said.Text]
}

func (g *graph) mcpConnection() *mcpConnection {
	return g.hold(mcpConnectionKey, func() Node { return &mcpConnection{} }).(*mcpConnection)
}

func (*mcpConnection) Name() string             { return mcpConnectionKey }
func (*mcpConnection) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (*mcpConnection) Below() []Node            { return nil }

func (n *mcpConnection) Problems() []problem.Problem {
	if why := n.unconnected.Load(); why != nil && !why.IsZero() {
		return []problem.Problem{{What: *why, Fix: said.T(said.Cmd("mcp", "connect")), Severity: problem.Attention}}
	}
	return nil
}

func connectMCP(ctx context.Context, a *App, n Node) error {
	why, err := a.mcpUnconnected(ctx)
	n.(*mcpConnection).unconnected.Store(&why)
	return err
}

func (a *App) mcpUnconnected(ctx context.Context) (said.Text, error) {
	vals, err := a.Settings()
	if err != nil || !vals.Bool(ConnectMCPSetting) {
		return said.Text{}, err
	}
	b, err := a.Backend()
	if err != nil {
		return said.Text{}, err
	}
	c, ok := b.MCP()
	if !ok {
		return said.Text{}, nil
	}
	if why, err := c.Check(ctx); err != nil || why == "" {
		return said.Text{}, err
	}
	if _, _, err := a.ConnectMCP(ctx); err != nil {
		return said.T("can't connect " + c.CLI + " to " + c.Name + "'s MCP server: " + err.Error()), nil
	}
	why, err := c.Problem(ctx)
	return said.T(why), err
}
