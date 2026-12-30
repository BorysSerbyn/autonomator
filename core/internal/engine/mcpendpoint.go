package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/mainloop"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const ConnectMCPSetting = "mcp.connect"

type mcpEndpoint struct {
	leafOfTheApp
	tending
	servedAt value[string]
	missing  value[stamped[string]]
}

func (g *graph) mcpEndpoint() *mcpEndpoint { return known(g, &mcpEndpoint{}) }

func (*mcpEndpoint) Name() string  { return "MCP endpoint" }
func (n *mcpEndpoint) Key() string { return n.Name() }

const (
	servingMCP = "serve MCP"
	servesMCP  = "serves"
	servedMCP  = "served"
)

func (g *graph) servesMCP() (lines streams.Lines, key string, needed bool) {
	return func(ctx context.Context, _ string, w io.Writer) error {
		events := streams.NewEmitter(w)
		defer func() { _ = events.Emit(servedMCP, nil) }()
		return g.mcp(ctx, func(url string) { _ = events.Emit(servesMCP, map[string]string{"at": url}) })
	}, "", g.mcp != nil
}

func (n *mcpEndpoint) servesEarly(r *streams.Runner) {
	for _, s := range n.streams {
		if run, needed := s.needed(); needed {
			r.Start(run)
		}
	}
}

func readWhereMCPIsServed(_ context.Context, _ *App, by mainloop.Fired) (ownChange[*mcpEndpoint], error) {
	evs := by.Observed
	if len(evs) == 0 {
		return nil, nil
	}
	at, _ := evs[len(evs)-1].Data["at"].(string)
	return func(n *mcpEndpoint) error { return n.servedAt.holds(at) }, nil
}

const mcpEndpointEvery = 5 * time.Minute

func readMCPEndpoint(ctx context.Context, a *App, by mainloop.Fired) (ownChange[*mcpEndpoint], error) {
	n, now := a.graph.mcpEndpoint(), time.Now()
	check, readFor, err := n.itsCheck(a)
	if err != nil || !by.ByHand && !n.missing.Load().due(now, mcpEndpointEvery, readFor) {
		return nil, err
	}
	why, err := check(ctx)
	if err != nil {
		return nil, err
	}
	return func(n *mcpEndpoint) error { return n.missing.holds(stamped[string]{why, readFor, now}) }, nil
}

func (n *mcpEndpoint) connect(a *App) toOutside {
	if why := n.missing.Load(); why == nil || why.Value == "" {
		return toOutside{}
	}
	return doing(func(ctx context.Context) error {
		want, served, err := n.registration(a)
		if err != nil || !served {
			return err
		}
		_, err = registry.ConnectMCP(ctx, a.graph.backend().env(), want)
		return err
	})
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
	b, err := a.graph.backend().chosen()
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
	if path, err := readLoginShellPath(); err == nil {
		_ = sysenv.UseLoginShellPath(path)
	}
	connected, err := registry.ConnectMCP(ctx, llm.Env{}, want)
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
