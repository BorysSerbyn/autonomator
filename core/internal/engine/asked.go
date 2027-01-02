package engine

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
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
	n := a.graph.automation(q.Name)
	if err := n.mayRun(d, q.DryRun); err != nil {
		return nil, err
	}
	if err := n.canBeRecorded(ctx); err != nil {
		return nil, err
	}
	if !q.Detach {
		ask := newRunAsk(ctx, occ, q.DryRun, q.Extra, log)
		a.graph.asks(ctx, ask)
		res, err := ask.wait(ctx)
		n.onceItShows(ctx)
		return res, err
	}
	ask := newRunAsk(p.ctx, occ, q.DryRun, q.Extra, logWriter{d.Name()})
	a.graph.asks(ctx, ask)
	select {
	case <-ask.begun:
		return nil, ask.neverBegan()
	case <-time.After(StartShows):
	case <-ctx.Done():
	}
	return nil, nil
}

func (n *automation) onceItShows(ctx context.Context) {
	_ = n.g.followsForAMinute(ctx, []looper.Event{{Stream: looper.StateChanges, About: looper.PartOf(n.Key(), theJobs)}})
}

const stopWait = time.Minute

func (p *pipeline) stopAsked(ctx context.Context, x stopAct) (Stopped, error) {
	g := p.a.graph
	name, job, oneOfThem := strings.Cut(x.Name, "/")
	n := g.automation(name)
	if n == nil || !n.present() {
		_, err := g.automationNamed(name)
		return Stopped{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, stopWait+n.stopGrace())
	defer cancel()
	jobs := slices.DeleteFunc(n.jobs(), func(j itsJob) bool { return j.Is.ended })
	switch {
	case oneOfThem:
		j, there := n.jobNamed(name + "/" + job)
		if jobs = []itsJob{j}; !there || j.Is.ended {
			return Stopped{}, errors.New(x.Name + " isn't running")
		}
	case !x.All && len(jobs) > 0:
		jobs = jobs[:1]
	}
	endsTheCatchUp := n.catchesUp() && (x.All || len(jobs) == 0 || isACatchUp(jobs[0]))
	if len(jobs) == 0 && !endsTheCatchUp {
		return Stopped{}, errors.New(name + " isn't running")
	}
	if endsTheCatchUp {
		if err := g.doesAndSaves(ctx, &catchUpEnded{Name: name, Stopped: true}); err != nil {
			return Stopped{}, err
		}
	}
	is := Stopped{Outcome: runstatus.OutcomeStopped}
	for _, j := range slices.Backward(jobs) {
		if r := runIn(j); g.queue.Stops(ctx, j.Name, ErrStopped) && ctx.Err() == nil {
			is.Outcome, is.Reason = r.ending.Outcome, r.ending.Reason
		}
	}
	if ctx.Err() != nil {
		return Stopped{}, errors.New("asked the run to stop, but it hasn't ended")
	}
	if n.onceItShows(ctx); endsTheCatchUp {
		return Stopped{Outcome: runstatus.OutcomeStopped, Reason: "its catch-up stopped; the gaps it didn't run stay gaps"}, nil
	}
	return is, nil
}

func (n *automation) stopGrace() time.Duration {
	if def := n.shown(); def != nil {
		return stopGraceOf(def.Definition)
	}
	return 0
}

type act interface {
	act(ctx context.Context, d *daemon, log io.Writer) (any, error)
}

func (x *defineAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.live.app.defineHere(ctx, *x, log)
}

func (x *deleteAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.deleteHere(ctx, *x)
}

func (x *settingChanged) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.changeSettingHere(ctx, x)
}

func (x *llmProviderListed) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.listLLMProviderHere(ctx, x)
}

func (x *providerSet) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	if err := d.live.app.setProviderHere(ctx, x); err != nil {
		return nil, err
	}
	return d.live.providerRow(x.Name)
}

func (x *templateInstallAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.live.app.installTemplateNamed(ctx, *x, log)
}

func (x *pageInstallAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.live.app.installPageHere(ctx, x.ID, x.Shown, log)
}

func (x *pageReviewAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.live.app.reviewPageAnew(ctx, x.ID, log)
}

func (x *pageDeclinedAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return struct{}{}, d.live.app.declinePageHere(ctx, x.ID)
}

func (x *pageUninstallAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.uninstallPageHere(ctx, x.ID, x.Copies)
}

func (x *templatesOverrideAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.live.app.overrideFromTemplates(ctx, OverrideAsked(*x), log)
}

func (x *templatesSkipAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.skipTemplateUpdates(x.Names)
}

type runAct RunAsked

func (x *runAct) act(ctx context.Context, d *daemon, log io.Writer) (any, error) {
	return d.pl.runAsked(ctx, RunAsked(*x), log)
}

func (c *Client) RunByDaemon(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error) {
	return requested[*RunResult](ctx, c, (*runAct)(&q), log)
}

type stopAct struct {
	Name string
	All  bool
}

func (x *stopAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.pl.stopAsked(ctx, *x)
}

func (c *Client) Stop(ctx context.Context, automationOrRun string, all bool) (Stopped, error) {
	return requested[Stopped](ctx, c, &stopAct{automationOrRun, all}, io.Discard)
}

func (x *checkAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	var things []thing
	for _, key := range x.Things {
		if n := d.live.thingAt(key); n != nil {
			things = append(things, n)
		}
	}
	return nil, errors.Join(d.live.follows(ctx, aCheck.to(things...)), d.live.readsWhatsOutdated(ctx))
}

func (x *exportAct) act(_ context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.export(x)
}

type catchUpAct struct {
	Name     string
	Backfill []time.Time
}

func (x *catchUpAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	n, err := d.live.automationNamed(x.Name)
	if err == nil {
		n.looksFirst(ctx)
		err = n.canStart()
	}
	if err != nil {
		return nil, err
	}
	return nil, d.live.app.requestCatchUp(ctx, x.Name, x.Backfill)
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
	return nil, d.live.openApps(ctx, x.Name)
}

type usageAct struct{ Provider string }

func (x *usageAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	if of := d.live.provider(x.Provider); x.Provider != "" {
		switch {
		case of == nil:
			return nil, d.live.missing(Providers, x.Provider)
		case !of.enabled():
			return nil, said.Errorf("%s is disabled, so its usage isn't read: `%s`", x.Provider, said.Cmd("providers", "enable", x.Provider))
		}
	}
	var each []*providerNode
	for n := range d.live.providersSetUp() {
		if x.Provider == n.name || x.Provider == "" && n.enabled() {
			each = append(each, n)
		}
	}
	if err := d.live.says(ctx, theUsage.to(each...)); err != nil {
		return nil, err
	}
	all, err := d.live.providersNow()
	if err != nil {
		return nil, err
	}
	reports := []usage.Report{}
	for _, p := range all {
		if p.Usage != nil && (x.Provider == p.Name || x.Provider == "" && p.Enabled) {
			is := *p.Usage
			is.Provider = p.Name
			reports = append(reports, is)
		}
	}
	return reports, nil
}

func (c *Client) Usage(ctx context.Context, provider string) ([]usage.Report, error) {
	return requested[[]usage.Report](ctx, c, &usageAct{provider}, io.Discard)
}

type setupAct struct{}

func (*setupAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	_ = d.live.says(ctx, whatsLeftToSetUp.to(d.live.theApp()))
	return setupOf(d.live)
}

func (c *Client) WatchSetup(ctx context.Context, each func(ToSetUp, error)) {
	followAll(ctx, c, askSetup, each)
}

func (c *Client) Setup() (ToSetUp, error) { return answered[ToSetUp](c, &setupAct{}) }

type pluginsCheckAct struct{ Names []string }

func (x *pluginsCheckAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	out, names := []PluginChecked{}, x.Names
	if len(names) == 0 {
		for p := range installed[*Plugin](d.live) {
			names = append(names, p.name)
		}
	}
	since := d.live.readPlugins(ctx, names)
	for _, name := range names {
		if p := d.live.pluginNamed(name); p != nil {
			out = append(out, p.checked(since))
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
	for n := range installed[*automation](d.live) {
		if r := n.promptOf(); r != nil && slices.Contains(x.Names, n.name) {
			servers = append(servers, r.Servers...)
		}
	}
	slices.Sort(servers)
	if servers = slices.Compact(servers); len(servers) > 0 {
		d.live.readPlugins(ctx, servers)
	}
	d.live.asksTheirProviders(ctx, x.Names)
	out := []HookFacts{}
	for _, name := range x.Names {
		rd, err := d.live.readAndAssessed(name)
		if err != nil {
			return nil, err
		}
		rd.Check()
		v := rd.view(evaluating.Now(needsOfIts(rd.node)), evaluating.Now(d.live.theApp().listable))
		d.live.asOfNow(v.Dependencies)
		v.CheckedTools = rd.Tools
		out = append(out, *v)
	}
	return out, nil
}

func (c *Client) CheckedHookViews(ctx context.Context, names ...string) ([]HookFacts, error) {
	return requested[[]HookFacts](ctx, c, &hooksCheckAct{Names: names}, io.Discard)
}

type servedAct struct{ Provider string }

func (x *servedAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.app.servedBy(ctx, x.Provider)
}

func (c *Client) ModelsServed(ctx context.Context, provider string) (llm.Served, error) {
	return requested[llm.Served](ctx, c, &servedAct{provider}, io.Discard)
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

type providersCheckAct struct{ Name string }

func (x *providersCheckAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.checksProviders(ctx, x.Name)
}

func (c *Client) CheckProviders(ctx context.Context, name string) ([]Provider, error) {
	return requested[[]Provider](ctx, c, &providersCheckAct{name}, io.Discard)
}

type providerOffersAct struct{}

func (*providerOffersAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.providerOffers(ctx), nil
}

func (c *Client) ProviderOffers(ctx context.Context) (ProviderOffers, error) {
	return requested[ProviderOffers](ctx, c, &providerOffersAct{}, io.Discard)
}

type serverTryAct struct{ URL, Name string }

func (x *serverTryAct) act(ctx context.Context, d *daemon, _ io.Writer) (any, error) {
	return d.live.triesServer(ctx, x.URL, x.Name)
}

func (c *Client) TryServer(ctx context.Context, url, name string) (ServerTried, error) {
	return requested[ServerTried](ctx, c, &serverTryAct{url, name}, io.Discard)
}
