package engine

import (
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

const StartShows = 30 * time.Second

func (p *pipeline) runAsked(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
	a := p.a.graph.current()
	q.Extra = strings.TrimSpace(q.Extra)
	x, err := a.Runnable(q.Name)
	if err != nil {
		return nil, err
	}
	occ, err := a.RunNow(x, q.Event, time.Now())
	if err != nil {
		return nil, err
	}
	if err := a.CheckRun(x, q.DryRun); err != nil {
		return nil, err
	}
	if !q.Detach {
		ask := newRunAsk(ctx, q.DryRun, q.Extra, log)
		p.ask(x, occ, ask)
		return ask.wait(ctx)
	}
	ask := newRunAsk(p.ctx, q.DryRun, q.Extra, logWriter{x.Name()})
	p.ask(x, occ, ask)
	select {
	case <-ask.begun:
	case <-time.After(StartShows):
	case <-ctx.Done():
	}
	return nil, nil
}

const stopWait = time.Minute

func (p *pipeline) stopAsked(ctx context.Context, name string) (Stopped, error) {
	x, err := p.a.graph.automationNamed(name)
	if err != nil {
		return Stopped{}, err
	}
	asked := time.Now()
	catching := x.catchUp.stop(ErrStopped)
	waiting := p.drop(name, stoppedWhileWaiting) > 0
	running := x.hook.stop(ErrStopped)
	if !waiting && !running && !catching {
		return Stopped{}, errors.New(name + " isn't running")
	}
	ctx, cancel := context.WithTimeout(ctx, stopWait+p.stopGrace(name))
	defer cancel()
	x.hook.idle(ctx)
	x.catchUp.idle(ctx)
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
	if x, err := p.a.graph.current().Runnable(name); err == nil {
		return x.action.stopGrace()
	}
	return 0
}

var stoppedWhileWaiting = said.T("stopped on request (", said.Cmd("stop"), ") while waiting for its turn").String()

func (p *pipeline) catchUp(name string, backfill []time.Time) error {
	a := p.a.graph.current()
	x, err := a.Runnable(name)
	if err != nil {
		return err
	}
	n, err := p.a.graph.automationNamed(name)
	if err != nil {
		return err
	}
	if p.disp.Busy(n.catchUp.Name) {
		return errCatchingUp(name)
	}
	if err := a.addBackfilled(x, backfill); err != nil {
		return err
	}
	n.catchUp.swap(Trigger{}, catchUpAction{name}, false)
	p.runNow(p.ctx, n.catchUp)
	return nil
}

type catchUpAction struct{ name string }

func (c catchUpAction) Run(ctx context.Context, a *App, _ dispatch.Due, note func(runstatus.Run)) {
	started := time.Now()
	x, err := a.Runnable(c.name)
	if err == nil {
		_, err = a.CatchUp(ctx, x, func(ctx context.Context, occ occurrence.Actual) error {
			_, err := requested[*RunResult](ctx, a, &gapRunAct{x, occ}, io.Discard)
			return err
		})
	}
	note(runOutcome(started, time.Now(), nil, err))
}

func (catchUpAction) Missed(*App, dispatch.Due, time.Duration) {}

type gapRunAct struct {
	x   *Automation
	occ occurrence.Actual
}

func (r *gapRunAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	ask := newRunAsk(ctx, false, "", logWriter{r.x.Name()})
	d.pl.ask(r.x, r.occ, ask)
	return ask.wait(ctx)
}

type act interface {
	act(ctx context.Context, d *daemon, log io.Writer) (any, error)
}

type runAct RunAsked

func (x *runAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.pl.runAsked(ctx, RunAsked(*x), log)
}

func (a *App) RunByDaemon(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
	return requested[*RunResult](ctx, a, (*runAct)(&q), log)
}

type stopAct struct{ Name string }

func (x *stopAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.pl.stopAsked(ctx, x.Name)
}

func (a *App) Stop(ctx context.Context, name string) (Stopped, error) {
	return requested[Stopped](ctx, a, &stopAct{name}, io.Discard)
}

type catchUpAct struct {
	Name     string
	Backfill []time.Time
}

func (x *catchUpAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.pl.catchUp(x.Name, x.Backfill)
}

func (a *App) StartCatchUp(ctx context.Context, name string, backfill []time.Time) error {
	_, err := requested[any](ctx, a, &catchUpAct{name, backfill}, io.Discard)
	return err
}

type permissionAct struct{ Name string }

func (x *permissionAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.requestPermission(ctx, x.Name)
}

func (a *App) RequestPermission(ctx context.Context, name string) (PermissionRequestFacts, error) {
	return requested[PermissionRequestFacts](ctx, a, &permissionAct{name}, io.Discard)
}

func (a *App) OpenExternalApp(ctx context.Context, name string) error {
	_, err := requested[any](ctx, a, &appOpenAct{Name: name}, io.Discard)
	return err
}

type appOpenAct struct{ Name string }

func (x *appOpenAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.live.current().openUnheld(ctx, x.Name)
}

func (a *App) openAppsOf(ctx context.Context, plugin string) error {
	if !needsApps(a, plugin) {
		return nil
	}
	_, err := requested[any](ctx, a, &pluginAppsAct{Plugin: plugin}, io.Discard)
	return err
}

type pluginAppsAct struct{ Plugin string }

func (x *pluginAppsAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return nil, d.live.current().openPluginApps(ctx, x.Plugin)
}

type usageAct struct{}

func (*usageAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	h := d.live.hook(checkingUsage)
	d.pl.runNowAndWait(ctx, h)
	if run := h.LastRun(); run != nil && run.Outcome == runstatus.OutcomeFailed {
		return nil, errors.New(run.Reason)
	}
	if r := d.live.top().usage.Load(); r != nil {
		return *r, nil
	}
	return nil, errors.New("the usage isn't read yet")
}

func (a *App) Usage(ctx context.Context) (usage.Report, error) {
	return requested[usage.Report](ctx, a, &usageAct{}, io.Discard)
}

func (d *daemon) readPlugins(ctx context.Context, names []string) (since time.Time, unopened map[string]error) {
	a, since := d.live.current(), time.Now()
	unopened = map[string]error{}
	for _, name := range names {
		if _, ok := a.Plugins.Find(name); ok {
			if err := a.openPluginApps(ctx, name); err != nil {
				unopened[name] = err
			}
		}
	}
	d.pl.askNowAndWait(ctx, d.live.hook(checkingMCPServers), names)
	d.pl.runNowAndWait(ctx, d.live.hook(offeringTools))
	return since, unopened
}

type pluginsCheckAct struct{ Names []string }

func (x *pluginsCheckAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	since, unopened := d.readPlugins(ctx, x.Names)
	a, out := d.live.current(), []PluginChecked{}
	for _, name := range x.Names {
		if p, ok := known(d.live, &Plugin{name: name}); ok {
			out = append(out, p.checked(a, since, unopened[name]))
		}
	}
	return out, nil
}

func (a *App) CheckPlugins(ctx context.Context, names ...string) ([]PluginChecked, error) {
	return requested[[]PluginChecked](ctx, a, &pluginsCheckAct{names}, io.Discard)
}

type hooksCheckAct struct{ Names []string }

func (x *hooksCheckAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	var servers []string
	for _, n := range installed[*automation](d.live) {
		if r := n.promptOf(); r != nil && (len(x.Names) == 0 || slices.Contains(x.Names, n.name)) {
			servers = append(servers, r.Servers...)
		}
	}
	slices.Sort(servers)
	if servers = slices.Compact(servers); len(servers) > 0 {
		d.readPlugins(ctx, servers)
	}
	return (&hooksAsked{Names: x.Names, Check: true}).answer(ctx, d.live)
}

func (a *App) CheckedHookViews(ctx context.Context, names ...string) ([]HookFacts, error) {
	return requested[[]HookFacts](ctx, a, &hooksCheckAct{Names: names}, io.Discard)
}

type toolsAct struct{ Servers, Tools []string }

func (x *toolsAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	d.readPlugins(ctx, x.Servers)
	return matchTools(x.Servers, x.Tools, d.live.offeredBy(x.Servers)), nil
}

func askTools(ctx context.Context, a *App, servers, tools []string) (ToolsChecked, error) {
	return requested[ToolsChecked](ctx, a, &toolsAct{servers, tools}, io.Discard)
}
