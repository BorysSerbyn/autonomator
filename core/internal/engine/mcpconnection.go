package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const mcpConnectionKey = "mcp connection"

const ConnectMCPSetting = "mcp.connect"

type mcpConnection struct {
	ownedHook
	unconnected atomic.Pointer[said.Text]
}

func (g *graph) mcpConnection() *mcpConnection {
	return g.hold(mcpConnectionKey, func() Node {
		n := &mcpConnection{}
		n.hook = every("connect the MCP server", 5*time.Minute, task(n.connect))
		return n
	}).(*mcpConnection)
}

func (*mcpConnection) Name() string { return mcpConnectionKey }
func (*mcpConnection) key() string  { return mcpConnectionKey }

func (n *mcpConnection) Problems() []problem.Problem {
	out := n.ownedHook.Problems()
	if why := n.unconnected.Load(); why != nil && !why.IsZero() {
		out = append(out, problem.Problem{What: *why, Fix: said.T(said.Cmd("mcp", "connect")), Severity: problem.Attention})
	}
	return out
}

func readMCPConnection(ctx context.Context, a *App, n Node) error {
	_, why, err := a.mcpReading(ctx, false)
	n.(*mcpConnection).unconnected.Store(&why)
	return err
}

func (n *mcpConnection) connect(ctx context.Context, a *App) error {
	if why := n.unconnected.Load(); why == nil || why.IsZero() {
		return nil
	}
	c, why, err := a.mcpReading(ctx, true)
	if err != nil || why.IsZero() {
		n.unconnected.Store(&why)
		return err
	}
	if _, _, err := a.ConnectMCP(ctx); err != nil {
		return err
	}
	read, err := c.Problem(ctx)
	why = said.T(read)
	n.unconnected.Store(&why)
	return err
}

func (a *App) mcpReading(ctx context.Context, fresh bool) (llm.MCPConfig, said.Text, error) {
	vals, err := a.Settings()
	if err != nil || !vals.Bool(ConnectMCPSetting) {
		return llm.MCPConfig{}, said.Text{}, err
	}
	b, err := a.Backend()
	if err != nil {
		return llm.MCPConfig{}, said.Text{}, err
	}
	c, ok := b.MCP()
	if !ok {
		return c, said.Text{}, nil
	}
	read := c.Check
	if fresh {
		read = c.Problem
	}
	why, err := read(ctx)
	return c, said.T(why), err
}
