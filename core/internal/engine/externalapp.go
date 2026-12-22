package engine

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type appDefinition struct {
	apps.Definition
	Approval trust.Approval
}

func (x *appDefinition) Settings() []settings.Setting      { return nil }
func (x *appDefinition) Store() Store                      { return Apps }
func (x *appDefinition) Section() string                   { return Apps.Name() }
func (x *appDefinition) secretPrefix() string              { return Apps.Noun() }
func (x *appDefinition) secrets() []programs.Secret        { return nil }
func (x *appDefinition) turnOn(*App) (TurnOn, error)       { return TurnOn{}, nil }
func (x *appDefinition) approved() (trust.Approval, error) { return x.Approval, nil }

func appApproval(d apps.Definition) trust.Approval {
	return trust.Approval{ExternalApp: &trust.ExternalApp{Running: d.Checksums[d.Running], Start: d.Checksums[d.Start], Stop: d.Checksums[d.Stop],
		Description: programs.ChecksumText(d.Source())}}
}

type appStore struct{ place }

func (x *appDefinition) executables() map[string]string { return x.Checksums }

func (s *appStore) read(l Layout, name string) (Installation, error) {
	return approvedApp(apps.ReadIn(s.dir(l), name))
}

func (s *appStore) placed(l Layout, x Installation, staged string) (Installation, error) {
	return approvedApp(apps.Placed(s.dir(l), x.(*appDefinition).Definition, staged))
}

func approvedApp(d apps.Definition, err error) (Installation, error) {
	if err != nil {
		return nil, err
	}
	return &appDefinition{d, appApproval(d)}, nil
}

func (s *appStore) parse(name, from string, raw []byte) (Installation, error) {
	d, err := apps.Parse(name, from, string(raw))
	return &appDefinition{Definition: d}, err
}

func (s *appStore) define(_ context.Context, a *App, x Installation, staged string, replace bool) (Defined, error) {
	return Defined{Path: s.file(a.Layout, x.Name())}, a.written(x, staged, replace, false)
}

func (s *appStore) stage(l Layout, x Installation) (string, error) {
	return apps.Stage(s.dir(l), x.(*appDefinition).Definition)
}

func (s *appStore) write(l Layout, x Installation, staged string) error {
	return apps.Write(s.dir(l), x.(*appDefinition).Definition, staged)
}

func (s *appStore) remove(l Layout, name string) error { return apps.Delete(s.dir(l), name) }

func (s *appStore) Read(t *templates.Template, path, text string) error {
	d, err := apps.Parse(t.Name, path, text)
	if err != nil {
		return err
	}
	t.Describe(d.Description())
	t.Executables = []string{programs.Beside(path, d.Running), programs.Beside(path, d.Start), programs.Beside(path, d.Stop)}
	return nil
}

func (s *appStore) node(_ *graph, name string) UserDefined { return newExternalApp(name) }

func (s *appStore) forget(g *graph, name string) (effect, error) {
	return (&appClosed{Name: name}).apply(g)
}

func (s *appStore) installFix(name string) said.Text { return appInstallFix(name) }

const scriptTimeout = 30 * time.Second

var appWait, appPoll = 20 * time.Second, 250 * time.Millisecond

func (e *ExternalApp) keepInLine(ctx context.Context, a *App) error {
	running, wants := e.wanted(a)
	if r := e.running.Load(); !wants || r != nil && *r == running {
		return nil
	}
	def, p := e.trustedDefinition()
	if p != nil {
		return (&problem.Problem{What: said.T("the app "+e.name+" ", p.What), Fix: p.Fix}).Err()
	}
	d := def.Definition
	now, err := e.checks.Check(ctx, d)
	if err != nil || now == running {
		return err
	}
	script, did := d.Start, "start"
	if !running {
		script, did = d.Stop, "stop"
	}
	if err := d.RunScript(ctx, script, scriptTimeout); err != nil {
		return fmt.Errorf("its %s script failed: %w", did, err)
	}
	switch {
	case e.await(ctx, d, running):
		return nil
	case running:
		return fmt.Errorf("it isn't running: its running script didn't say so within %s of its start script", appWait)
	}
	return fmt.Errorf("it's still running: its running script still said so %s after its stop script", appWait)
}

func (e *ExternalApp) wanted(a *App) (running, wants bool) {
	closed := e.closed.Load()
	switch {
	case len(e.holders()) > 0:
		return false, true
	case e.used():
		return true, true
	case blocking(e) != nil:
		return false, false
	}
	return true, closed != nil && closed.WasRunning || a.keptOpen(e)
}

func (e *ExternalApp) trustedDefinition() (*appDefinition, *problem.Problem) {
	def := e.definition.Load()
	if p := e.notLoading(def != nil); p != nil {
		return nil, p
	}
	if p := e.reviewOf(def).Problem; p != nil {
		return nil, p
	}
	return def, nil
}

func (e *ExternalApp) await(ctx context.Context, d apps.Definition, running bool) bool {
	deadline := time.Now().Add(appWait)
	for {
		if now, err := e.checks.Check(ctx, d); err == nil && now == running {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(appPoll):
		}
	}
}

func (a *App) heldBy(name string) []string { return a.graph.externalApp(name).holders() }

func (a *App) ExternalAppRunning(name string) bool {
	e := a.graph.externalApp(name)
	def, p := e.trustedDefinition()
	if p != nil {
		return false
	}
	running, err := e.checks.Recent(def.Definition)
	return err == nil && running
}

func appInstallFix(name string) said.Text {
	if t := shippedApp(name); t != nil {
		return said.T(said.Cmd("templates", "install", t.ID))
	}
	return said.T(said.CmdFrom("apps", "app", "add", name))
}

func shippedApp(name string) *templates.Template {
	list, err := shipped()
	if err != nil {
		return nil
	}
	if i := slices.IndexFunc(list, func(t templates.Template) bool { return t.Form == Apps && t.Name == name }); i >= 0 {
		return &list[i]
	}
	return nil
}

func (e *ExternalApp) view(a *App, users dependents) AppFacts {
	v := AppFacts{Name: e.name, HeldBy: a.heldBy(e.name), Dependents: users.on(e), Problems: problem.Reasons(statustree.Reaching(e))}
	if d := e.definition.Load(); d != nil {
		script := func(path string) *ScriptFacts { return &ScriptFacts{path, d.Checksums[path]} }
		v.FileFacts, v.Changes = fileFacts(d.File), e.reviewOf(d).Changes
		v.RunningScript, v.Start, v.Stop = script(d.Running), script(d.Start), script(d.Stop)
	}
	if def, p := e.trustedDefinition(); p == nil {
		var err error
		v.Trusted = true
		if v.Running, err = e.checks.Recent(def.Definition); err != nil {
			v.RunningError = err.Error()
		}
	}
	return v
}

type ExternalApp struct {
	Installed
	definition atomic.Pointer[appDefinition]
	closed     atomic.Pointer[closedApp]
	running    atomic.Pointer[bool]
	claims     atomic.Pointer[[]appClaim]
	keeper     *Actuator
	checks     apps.RunningChecks
}

const (
	checkingApps = "check the apps"
	appsEvery    = 30 * time.Second
)

var appRetry = 5 * time.Minute

type appRead struct {
	Name    string
	Running *bool
}

func (c *appRead) apply(g *graph) (effect, error) {
	e := keep(g, newExternalApp(c.Name))
	reopened := c.Running != nil && *c.Running && e.closed.Load() != nil && len(e.holders()) == 0
	if reopened {
		e.closed.Store(nil)
	}
	if was := e.running.Swap(c.Running); !reopened && (was == c.Running || was != nil && c.Running != nil && *was == *c.Running) {
		return effect{}, nil
	}
	return changed(e), nil
}

func newExternalApp(name string) *ExternalApp {
	return &ExternalApp{Installed: Installed{store: Apps, name: name}}
}

func (e *ExternalApp) present() bool     { return hasFile(e) }
func (*ExternalApp) needs() Dependencies { return nil }

func (e *ExternalApp) defined() Installation {
	if def := e.definition.Load(); def != nil {
		return def
	}
	return nil
}

func (e *ExternalApp) take(x Installation, why *unloaded) bool {
	def, _ := x.(*appDefinition)
	return takeInto(&e.Installed, &e.definition, def, why)
}

func (e *ExternalApp) bring(g *graph) {
	var last appTry
	e.keeper = g.actuator("keep "+e.name+" open", changeTo(e), said.T(said.Cmd("apps", "open", e.name)), func(ctx context.Context, d dispatch.Due) error {
		now, asked := time.Now(), e.asked()
		if wait := last.at.Add(appRetry).Sub(now); last.failed != nil && asked == last.asked && wait > 0 && !byHand(d) {
			d.Again(wait)
			return last.failed
		}
		err := e.keepInLine(ctx, g.app)
		last = appTry{asked: asked, at: now, failed: err}
		if err != nil {
			d.Again(appRetry)
		}
		return err
	})
}

type appTry struct {
	asked  string
	at     time.Time
	failed error
}

func (e *ExternalApp) asked() string {
	return fmt.Sprint(e.claimsNow(), e.running.Load() != nil && *e.running.Load(), e.closed.Load() != nil)
}

func (e *ExternalApp) components() []hookOwner { return []hookOwner{e.keeper} }

func (e *ExternalApp) keeping() *Hook { return e.keeper.hook }

func (e *ExternalApp) Below() []statustree.Node { return brought(e.keeper) }

func (*ExternalApp) called() string             { return "app" }
func (*ExternalApp) outcome() runstatus.Outcome { return runstatus.OutcomeFailed }

const appKey = "app:"

func (e *ExternalApp) Key() string { return appKey + e.Name() }

func (e *ExternalApp) describe(a *App, r *DependencyFacts) {
	v := e.view(a, dependents{})
	r.App = &v
}

func (e *ExternalApp) installedWhenNeeded() bool {
	return !e.present() && shippedApp(e.name) != nil
}

type savedExternalApp struct {
	savedInstallation
	Closed *closedApp `json:"closed,omitempty"`
}

func (e *ExternalApp) saved() any {
	v := savedExternalApp{savedInstallation: e.kept(), Closed: e.closed.Load()}
	if v.empty() && v.Closed == nil {
		return nil
	}
	return v
}

func (e *ExternalApp) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedExternalApp](states, key)
	e.keep(v.savedInstallation)
	e.closed.Store(v.Closed)
	return err
}

func (e *ExternalApp) unusable() *problem.Problem {
	_, p := e.trustedDefinition()
	return p
}

func (e *ExternalApp) Verdict() statustree.Verdict {
	var out []problem.Problem
	if unusable := e.unusable(); unusable != nil && !e.installedWhenNeeded() {
		out = append(out, blocks(e, *unusable))
	}
	return statustree.Verdict{Problems: out}
}

type appOffer struct {
	name   string
	closed bool
	heldBy []string
}

func (e *ExternalApp) Offers() any {
	r := e.running.Load()
	return appOffer{name: e.name, closed: r != nil && !*r, heldBy: e.holders()}
}

func (e *ExternalApp) watched(a *App) bool {
	return e.claimed() || e.closed.Load() != nil || e.streamsNeed() || a.keptOpen(e)
}

func (e *ExternalApp) streamsNeed() bool { return e.g != nil && e.g.neededRunning(e) }

func (e *ExternalApp) claim(c *appsClaimed, off bool) { c.claim(e.name, off) }

func (a *App) installShipped(ctx context.Context, name string) error {
	t := shippedApp(name)
	if t == nil || a.graph.at(Apps, name) != nil {
		return nil
	}
	if _, _, err := a.InstallTemplate(ctx, TemplatePlan{Name: name, Template: *t}, nil, io.Discard); err != nil {
		return err
	}
	if err := a.trustNow(name); err != nil {
		return err
	}
	logf("apps: installed %s from %s", name, t.ID)
	return nil
}

type keepsOpen interface {
	statustree.Node
	keepsOpen(e *ExternalApp) bool
}

func (a *App) keptOpen(e *ExternalApp) bool {
	if !a.Settings().Bool("apps.keep-open") {
		return false
	}
	return slices.ContainsFunc(installed[keepsOpen](a.graph), func(n keepsOpen) bool { return n.keepsOpen(e) })
}

type runsWithApps interface {
	statustree.Node
	needsRunning(app string) bool
}

func (g *graph) neededRunning(e *ExternalApp) bool {
	return slices.ContainsFunc(installed[runsWithApps](g), func(n runsWithApps) bool { return n.needsRunning(e.name) })
}
