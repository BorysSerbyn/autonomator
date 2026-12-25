package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

const StartShows = 30 * time.Second

func (p *pipeline) runAsked(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
	a := p.a.graph.app
	q.Extra = strings.TrimSpace(q.Extra)
	_ = a.graph.settle(ctx)
	d, err := a.readAutomation(q.Name)
	if err != nil {
		return nil, err
	}
	occ, err := runNow(a, d.Definition, q.Event, time.Now())
	if err != nil {
		return nil, err
	}
	if err := a.graph.automation(q.Name).mayRun(d, q.DryRun); err != nil {
		return nil, err
	}
	if !q.Detach {
		ask := newRunAsk(ctx, q.DryRun, q.Extra, log)
		p.ask(d, occ, ask)
		return ask.wait(ctx)
	}
	ask := newRunAsk(p.ctx, q.DryRun, q.Extra, logWriter{d.Name()})
	p.ask(d, occ, ask)
	select {
	case <-ask.begun:
	case <-time.After(StartShows):
	case <-ctx.Done():
	}
	return nil, nil
}

const stopWait = time.Minute

func (p *pipeline) stopAsked(ctx context.Context, name string) (Stopped, error) {
	x := p.a.graph.automation(name)
	if x == nil || !x.present() {
		_, err := p.a.graph.automationNamed(name)
		return Stopped{}, err
	}
	asked := time.Now()
	catching := x.gaps.CatchingUp() != nil
	if catching {
		if err := p.a.graph.loop.apply(&catchUpEnded{Name: name, Stopped: true}); err != nil {
			return Stopped{}, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, stopWait+p.stopGrace(name))
	defer cancel()
	waiting := p.drop(name, stoppedWhileWaiting) > 0
	running := p.disp.Stop(ctx, name, ErrStopped)
	if !waiting && !running && !catching {
		return Stopped{}, errors.New(name + " isn't running")
	}
	if ctx.Err() != nil {
		return Stopped{}, errors.New("asked the run to stop, but it hasn't ended")
	}
	if catching {
		return Stopped{Outcome: runstatus.OutcomeStopped, Reason: "its catch-up stopped; the gaps it didn't run stay gaps"}, nil
	}
	if run := x.hook.LastRun(); run != nil && !cmp.Or(run.QueuedAt, &run.StartedAt).After(asked) {
		return Stopped{Outcome: run.Outcome, Reason: run.Reason}, nil
	}
	return Stopped{Outcome: runstatus.OutcomeStopped}, nil
}

func (p *pipeline) stopGrace(name string) time.Duration {
	if def := p.a.graph.automation(name).shown(); def != nil {
		return stopGraceOf(def.Definition)
	}
	return 0
}

var stoppedWhileWaiting = said.T("stopped on request (", said.Cmd("stop"), ") while waiting for its turn").String()

type act interface {
	act(ctx context.Context, d *daemon, log io.Writer) (any, error)
}

func (x *defineAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.defineHere(ctx, *x)
}

func (x *deleteAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.deleteHere(ctx, *x)
}

func (x *settingChanged) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.changeSettingHere(ctx, x)
}

type pluginAddAct struct {
	Name, AccountOf string
	Spec            mcp.ServerSpec
	Perms           []string
	Staged          string
	Replace         bool
}

type PluginAdded struct {
	Server config.Server `json:"server"`
	Trial  plugins.Trial `json:"trial"`
}

func (x *pluginAddAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	set := d.live.app.Plugins
	if x.AccountOf != "" {
		return PluginAdded{}, set.AddAccount(x.Name, x.AccountOf)
	}
	server, trial, err := set.Add(ctx, x.Name, x.Spec, x.Perms, x.Staged, x.Replace, func() {
		fmt.Fprintf(log, "Trying %s: starting it, MCP handshake, listing its tools…\n", x.Name)
	})
	return PluginAdded{server, trial}, err
}

func (o *CommandsOwn) AddPlugin(ctx context.Context, name string, spec mcp.ServerSpec, perms []string, dir string, replace bool, log io.Writer) (PluginAdded, error) {
	x := pluginAddAct{Name: name, Spec: spec, Perms: perms, Replace: replace}
	if dir != "" {
		if err := o.stagingAllowed(); err != nil {
			return PluginAdded{}, err
		}
		var err error
		if x.Staged, err = o.Layout.plugins(o.secrets).Stage(name, dir); err != nil {
			return PluginAdded{}, err
		}
		defer func() { _ = os.RemoveAll(x.Staged) }()
	}
	return requested[PluginAdded](ctx, o.Client, &x, log)
}

func (c *Client) AddAccount(ctx context.Context, name, of string) error {
	_, err := requested[PluginAdded](ctx, c, &pluginAddAct{Name: name, AccountOf: of}, io.Discard)
	return err
}

type pluginRemoveAct struct{ Name string }

type PluginRemoved struct {
	AccountOf string `json:"accountOf,omitempty"`
}

func (x *pluginRemoveAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	a := d.live.app
	of, err := a.Plugins.Remove(x.Name, a.Forgetting())
	return PluginRemoved{of}, err
}

func (c *Client) RemovePlugin(ctx context.Context, name string) (PluginRemoved, error) {
	return requested[PluginRemoved](ctx, c, &pluginRemoveAct{name}, io.Discard)
}

func (x *templateInstallAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.live.app.installTemplateNamed(ctx, *x, log)
}

func (x *templatesOverrideAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.live.app.overrideFromTemplates(ctx, x.Names, log)
}

func (x *templatesSkipAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.live.app.skipTemplateUpdates(x.Names)
}

type runAct RunAsked

func (x *runAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.pl.runAsked(ctx, RunAsked(*x), log)
}

func (c *Client) RunByDaemon(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
	return requested[*RunResult](ctx, c, (*runAct)(&q), log)
}

type stopAct struct{ Name string }

func (x *stopAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.pl.stopAsked(ctx, x.Name)
}

func (c *Client) Stop(ctx context.Context, name string) (Stopped, error) {
	return requested[Stopped](ctx, c, &stopAct{name}, io.Discard)
}

func (x *checkAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	var checks []*Hook
	for _, key := range x.Things {
		if n, made := d.live.exists.At(key).(keepsElements); made && n.check() != nil {
			checks = append(checks, n.check())
		}
	}
	return nil, d.live.run(ctx, checks...)
}

func (x *exportAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.export(x)
}

type catchUpAct struct {
	Name     string
	Backfill []time.Time
}

func (x *catchUpAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	if err := d.live.app.requestCatchUp(x.Name, x.Backfill); err != nil {
		return nil, err
	}
	d.pl.startsWhatsLeft(x.Name)
	return nil, nil
}

func (c *Client) StartCatchUp(ctx context.Context, name string, backfill []time.Time) error {
	_, err := requested[any](ctx, c, &catchUpAct{name, backfill}, io.Discard)
	return err
}

type permissionAct struct{ Name string }

func (x *permissionAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.permissionRequest(ctx, x.Name)
}

func (c *Client) RequestPermission(ctx context.Context, name string) (PermissionRequestFacts, error) {
	return requested[PermissionRequestFacts](ctx, c, &permissionAct{name}, io.Discard)
}

func (c *Client) OpenExternalApp(ctx context.Context, name string) error {
	_, err := requested[any](ctx, c, &appOpenAct{Name: name}, io.Discard)
	return err
}

type appOpenAct struct{ Name string }

func (x *appOpenAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.pl.openApps(ctx, x.Name)
}

type usageAct struct{}

func (*usageAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	if err := d.pl.runNowAndWait(ctx, d.live.backend().counter); err != nil {
		return nil, err
	}
	if r := d.live.backend().usage.Load(); r != nil {
		return r.Value, nil
	}
	return nil, errors.New("the usage isn't read yet")
}

func (c *Client) Usage(ctx context.Context) (usage.Report, error) {
	return requested[usage.Report](ctx, c, &usageAct{}, io.Discard)
}

type setupAct struct{}

func (*setupAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	d.readLocally(ctx, d.live.permissionSystem().checker)
	return setupOf(d.live)
}

func (c *Client) Setup() ([]SetupProblem, error) { return answered[[]SetupProblem](c, &setupAct{}) }

type pluginsCheckAct struct{ Names []string }

func (x *pluginsCheckAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	a, out, names := d.live.app, []PluginChecked{}, x.Names
	if len(names) == 0 {
		for _, p := range d.live.config().read().plugins {
			names = append(names, p.Name)
		}
	}
	since := d.live.readPlugins(ctx, names)
	for _, name := range names {
		if p, ok := made(d.live, &Plugin{name: name}); ok {
			out = append(out, p.checked(a, since))
		}
	}
	return out, nil
}

func (c *Client) CheckPlugins(ctx context.Context, names ...string) ([]PluginChecked, error) {
	return requested[[]PluginChecked](ctx, c, &pluginsCheckAct{names}, io.Discard)
}

type hooksCheckAct struct{ Names []string }

func (x *hooksCheckAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	var servers []string
	for _, n := range installed[*automation](d.live) {
		if r := n.promptOf(); r != nil && slices.Contains(x.Names, n.name) {
			servers = append(servers, r.Servers...)
		}
	}
	slices.Sort(servers)
	if servers = slices.Compact(servers); len(servers) > 0 {
		d.live.readPlugins(ctx, servers)
	}
	a, now := d.live.app, time.Now()
	out := []HookFacts{}
	for _, name := range x.Names {
		rd, err := d.live.readAndAssessed(name)
		if err != nil {
			return nil, err
		}
		rd.Check(ctx, a)
		v := view(a, rd, now)
		v.CheckedTools = rd.Tools
		out = append(out, v)
	}
	return out, nil
}

func (c *Client) CheckedHookViews(ctx context.Context, names ...string) ([]HookFacts, error) {
	return requested[[]HookFacts](ctx, c, &hooksCheckAct{Names: names}, io.Discard)
}

type backendAct struct{}

func (*backendAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	if err := d.pl.runNowAndWait(ctx, d.live.backend().checker); err != nil {
		return nil, err
	}
	r := d.live.backend().reading.Load()
	return BackendState{State: r.state, Chosen: r.chosen}, r.err
}

func (c *Client) BackendState(ctx context.Context) (BackendState, error) {
	return requested[BackendState](ctx, c, &backendAct{}, io.Discard)
}

type servedAct struct{}

func (*servedAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	b, err := d.live.app.Backend()
	if err != nil {
		return nil, err
	}
	s, ok := b.(llm.ServesModels)
	if !ok {
		return nil, errors.New("the " + b.Name() + " backend doesn't say which models it has")
	}
	return s.Served(ctx), nil
}

func (c *Client) ModelsServed(ctx context.Context) (llm.Served, error) {
	return requested[llm.Served](ctx, c, &servedAct{}, io.Discard)
}

type reachAct struct{ Name string }

func (x *reachAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	h, err := d.live.app.readAutomation(x.Name)
	if err != nil || h.Prompt == nil {
		return reached{}, err
	}
	return reachOf(ctx, d.live.app, h), nil
}

type compactAct struct{ Hook string }

func (c *Client) CompactMemories(ctx context.Context, hook string) (CompactOutput, error) {
	return requested[CompactOutput](ctx, c, &compactAct{hook}, io.Discard)
}

func (x *compactAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.compacted(ctx, x.Hook)
}

func (c *Client) InspectTrust(ctx context.Context, name string, v *HookFacts) error {
	r, err := requested[reached](ctx, c, &reachAct{name}, io.Discard)
	v.CheckedTools, v.ToolsError, v.Warnings = r.CheckedTools, r.ToolsError, append(v.Warnings, r.Warnings...)
	return err
}
