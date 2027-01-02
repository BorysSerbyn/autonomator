package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/sysenv"
)

const ConnectMCPSetting = "mcp.connect"

type mcpEndpoint struct {
	leafOfTheApp
	tending
	servedAt state.Value[string]
	missing  state.Value[stamped[string]]
}

func (g *graph) mcpEndpoint() *mcpEndpoint { return known(g, &mcpEndpoint{}) }

func (*mcpEndpoint) Name() string  { return "MCP endpoint" }
func (n *mcpEndpoint) Key() string { return n.Name() }

const (
	servingMCP = "serve MCP"
	servesMCP  = "serves"
	servedMCP  = "served"
)

func (g *graph) servesMCP() source {
	served := evaluating.State(state.PartOf(theAppsKey, whatRunsTheStreams), func() bool { return g.mcp != nil })
	return reads(served, func(bool) streams.Lines { return g.printMCP })
}

func (g *graph) printMCP(ctx context.Context, _ string, w io.Writer) error {
	events := streams.NewEmitter(w)
	defer func() { _ = events.Emit(servedMCP, nil) }()
	return g.mcp(ctx, func(url string) { _ = events.Emit(servesMCP, map[string]string{"at": url}) })
}

func (t *tending) runsItsStreams(r *streams.Runner) {
	for _, s := range t.streams {
		if of := evaluating.Now(s.from.of); of != nil {
			r.Start(streams.Run{Stream: s.opens(of), Key: of})
		}
	}
}

func readWhereMCPIsServed(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*mcpEndpoint], error) {
	evs := by.Events
	if len(evs) == 0 {
		return nil, nil
	}
	at, _ := observed(evs[len(evs)-1]).Data["at"].(string)
	return func(w state.Write, n *mcpEndpoint) error { return n.servedAt.Holds(w, at) }, nil
}

const mcpEndpointEvery = 5 * time.Minute

func readMCPEndpoint(ctx context.Context, a *App, by sequencer.Fired) (ownChange[*mcpEndpoint], error) {
	n, now := a.graph.mcpEndpoint(), time.Now()
	check, readFor, err := n.itsCheck(a)
	if err != nil || mayKeepItsReading(n.checker, by) && !n.missing.Load().due(now, mcpEndpointEvery, readFor) {
		return nil, err
	}
	why, err := check(ctx)
	if err != nil && why == "" {
		return nil, err
	}
	return func(w state.Write, n *mcpEndpoint) error {
		return n.missing.Holds(w, stamped[string]{why, readFor, now})
	}, err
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
		_, err = registry.ConnectMCP(ctx, a.connectsItself(), want)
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
	to := a.connectsItself()
	if len(to) == 0 {
		return nothing, "", nil
	}
	want, served, err := n.registration(a)
	if err != nil || !served {
		return nothing, "", err
	}
	var names []string
	for _, b := range to {
		names = append(names, b.Name())
	}
	return func(ctx context.Context) (string, error) {
		var each []string
		var errs []error
		for _, b := range to {
			if c, connects := b.MCP(); connects {
				why, err := c.Problem(ctx, want)
				errs = append(errs, err)
				if why != "" {
					each = append(each, why)
				}
			}
		}
		return strings.Join(each, "; "), errors.Join(errs...)
	}, fmt.Sprintf("%v %+v", names, want), nil
}

func (a *App) connectsItself() (to []llm.Backend) {
	for _, name := range registry.Names() {
		if n := a.graph.provider(name); n != nil && n.present() && n.enabled() {
			to = append(to, registry.Of(name, api.Connection{}, n.env()))
		}
	}
	return to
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
	connected, err := registry.ConnectMCP(ctx, registry.All(llm.Env{}), want)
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
