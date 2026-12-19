package engine

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const ConnectMCPSetting = "mcp.connect"

type mcpConnection struct {
	ownedHook
	missing atomic.Pointer[string]
}

func (g *graph) mcpConnection() *mcpConnection {
	n, _ := known(g, &mcpConnection{})
	return n
}

const readingMCPConnection = "check the MCP connection"

func newMCPConnection() *mcpConnection {
	n := &mcpConnection{}
	n.hook = newHook("connect the MCP server", Trigger{On: &hooks.On{Stream: readingMCPConnection}, Trigger: occurrence.Trigger{Staleness: dispatch.NeverStale, Batch: true}}, task(n.connect), false)
	return n
}

func (*mcpConnection) Name() string         { return "" }
func (*mcpConnection) Kind() runstatus.Kind { return runstatus.KindMCPConnection }

func (n *mcpConnection) Problems() []problem.Problem {
	out := n.ownedHook.Problems()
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
