package engine

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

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
	connector *Actuator
	retrier   *Actuator
	missing   atomic.Pointer[stamped[string]]
	cantServe atomic.Pointer[string]
}

func (g *graph) mcpEndpoint() *mcpEndpoint {
	n, _ := known(g, &mcpEndpoint{})
	return n
}

const readingMCPEndpoint = "check the MCP connection"

func (n *mcpEndpoint) bring(g *graph) {
	n.connector = g.actuator("connect the MCP server", keeping(n), said.T(said.Cmd("mcp", "connect")), func(ctx context.Context) error { return n.connect(ctx, g.app) })
	n.retrier = n.connector.onTheClock(mcpEndpointEvery)
}

func (n *mcpEndpoint) components() []hookOwner  { return []hookOwner{n.connector, n.retrier} }
func (n *mcpEndpoint) Below() []statustree.Node { return brought(n.connector, n.retrier) }

func (*mcpEndpoint) Name() string  { return "MCP endpoint" }
func (n *mcpEndpoint) Key() string { return n.Name() }

func (n *mcpEndpoint) Problems() []problem.Problem {
	var out []problem.Problem
	if why := n.cantServe.Load(); why != nil {
		out = append(out, problem.Problem{What: said.T("can't serve MCP: " + *why), Severity: problem.Error,
			Fix: said.T("fix what it says, then restart the daemon: `", said.Cmd("login-items", "stop"), "`, then `", said.Cmd("login-items", "start"), "`")})
	}
	return out
}

func (g *graph) serveMCP(ctx context.Context, serve []ServeMCP) (wait func()) {
	var waits []func()
	for _, start := range serve {
		w, err := start(ctx)
		if err != nil {
			logf("can't serve MCP: %v", err)
			n := g.mcpEndpoint()
			_ = g.loop.apply(foundOn(n, &n.cantServe, err.Error()))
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

const mcpEndpointEvery = 5 * time.Minute

func readMCPEndpoint(ctx context.Context, a *App, d dispatch.Due) ([]Mutation, error) {
	n, now := a.graph.mcpEndpoint(), time.Now()
	check, readFor, err := a.mcpCheck()
	if err != nil || !byHand(d) && !n.missing.Load().due(now, mcpEndpointEvery, readFor) {
		return nil, err
	}
	why, err := check(ctx)
	if err != nil {
		return nil, err
	}
	return []Mutation{stampedOn(n, &n.missing, why, readFor, now)}, nil
}

func (n *mcpEndpoint) connect(ctx context.Context, a *App) error {
	if why := n.missing.Load(); why == nil || why.Value == "" {
		return nil
	}
	_, _, err := a.ConnectMCP(ctx)
	return err
}

func (a *App) mcpCheck() (check func(context.Context) (string, error), readFor string, err error) {
	nothing := func(context.Context) (string, error) { return "", nil }
	vals, err := a.Settings()
	if err != nil || !vals.Bool(ConnectMCPSetting) {
		return nothing, "", err
	}
	if def, err := config.DefaultPath(); err != nil || def != a.Layout.Config() {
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
	want, err := a.mcpRegistration()
	if errors.Is(err, mcp.ErrNeverServed) {
		return nothing, "", nil
	}
	if err != nil {
		return nothing, "", err
	}
	return func(ctx context.Context) (string, error) { return c.Check(ctx, want) }, fmt.Sprintf("%s %+v", b.Name(), want), nil
}
