package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/userfiles"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type appInstallation struct{ apps.Definition }

func (x *appInstallation) Settings() []settings.Setting { return nil }
func (x *appInstallation) Store() Store                 { return Apps }
func (x *appInstallation) Section() string              { return Apps.Name() }
func (x *appInstallation) secretPrefix() string         { return Apps.Noun() }
func (x *appInstallation) secrets() []programs.Secret   { return nil }
func (x *appInstallation) turnOn(*App) (TurnOn, error)  { return TurnOn{}, nil }

func (x *appInstallation) approval(*App) (trust.Approval, error) {
	sums := map[string]string{}
	for what, path := range map[string]string{"running": x.Running, "start": x.Start, "stop": x.Stop} {
		sum, err := programs.Checksum(path)
		if err != nil {
			return trust.Approval{}, fmt.Errorf("its %s script can't be read: %w", what, err)
		}
		sums[what] = sum
	}
	return trust.Approval{ExternalApp: &trust.ExternalApp{Running: sums["running"], Start: sums["start"], Stop: sums["stop"],
		Description: programs.ChecksumText(x.Source())}}, nil
}

type appStore struct{ place }

func (s *appStore) load(l Layout) ([]Installation, []installation.Broken, error) {
	set, err := read.Apps(l.Apps())
	return folderLoad(set, err, func(d apps.Definition) Installation { return &appInstallation{d} })
}

func (s *appStore) add(a *App, w userfiles.Writers, name, from string, replace bool) (string, error) {
	return a.AddExternalApp(w, name, from, replace)
}

func (s *appStore) writer(w userfiles.Writers) userfiles.Writer { return w.Apps }

func (s *appStore) Read(t *templates.Template, path, text string) error {
	d, err := read.App(t.Name, path, text)
	if err != nil {
		return err
	}
	t.Describe(d.Description())
	t.Executables = []string{programs.Beside(path, d.Running), programs.Beside(path, d.Start), programs.Beside(path, d.Stop)}
	return nil
}

func (s *appStore) node(_ *graph, name string) owner { return newExternalApp(name) }

func (s *appStore) forget(a *App, name string) error { return a.forgetHolds(name) }

func (s *appStore) installFix(name string) said.Text { return appInstallFix(name) }

func ExternalAppInstallation(d apps.Definition) Installation { return &appInstallation{d} }

func (a *App) AddExternalApp(w userfiles.Writers, name, from string, replace bool) (string, error) {
	return addFolder(a, w.Apps, Apps, name, from, replace)
}

func (a *App) ExternalApps() ([]apps.Definition, []installation.Broken, error) {
	installations, broken, err := a.installed(Apps)
	var out []apps.Definition
	for _, x := range installations {
		out = append(out, x.(*appInstallation).Definition)
	}
	return out, broken, err
}

func (a *App) FindExternalApp(name string) (apps.Definition, error) {
	x, err := a.find(Apps, name)
	if err != nil {
		return apps.Definition{}, err
	}
	return x.(*appInstallation).Definition, nil
}

const scriptTimeout = 30 * time.Second

var appWait, appPoll = 20 * time.Second, 250 * time.Millisecond

func (a *App) installedApp(name string, what said.Text) (apps.Definition, error) {
	d, err := a.FindExternalApp(name)
	if err != nil && !Apps.Exists(a, name) {
		return d, (&problem.Problem{What: said.T(what, ", which isn't installed"), Fix: appInstallFix(name)}).Err()
	}
	return d, err
}

func (e *ExternalApp) keepInLine(ctx context.Context, a *App) error {
	running, wants := e.wanted(a)
	switch r := e.running.Load(); {
	case !wants || r != nil && *r == running:
		return nil
	case !e.claimed() && e.failedLately():
		return errTriesLater
	}
	d, err := a.installedApp(e.name, said.T("it's asked to open or close the app "+e.name))
	if err != nil {
		return err
	}
	if err := a.appScriptsTrusted(d); err != nil {
		return err
	}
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

func (e *ExternalApp) failedLately() bool {
	r := lastFailed(e.keeper.hook, e.retrier.hook)
	return r != nil && r.FinishedAt != nil && time.Since(*r.FinishedAt) < appRetry
}

func (a *App) appScriptsTrusted(d apps.Definition) error {
	if p := a.graph.externalApp(d.Name()).reviewOf(approvalOf(a, ExternalAppInstallation(d))).Problem; p != nil {
		return (&problem.Problem{What: said.T(d.Name()+" ", p.What), Fix: p.Fix}).Err()
	}
	return nil
}

func (a *App) appRunning(d apps.Definition) bool {
	if a.appScriptsTrusted(d) != nil {
		return false
	}
	running, err := a.graph.externalApp(d.Name()).checks.Recent(d)
	return err == nil && running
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

func (e *ExternalApp) state() (apps.Definition, *problem.Problem) {
	if p := e.unusable(); p != nil {
		return apps.Definition{}, p
	}
	return *e.defined.Load().app(), nil
}

func (a *App) ExternalAppRunning(name string) bool {
	d, err := a.FindExternalApp(name)
	return err == nil && a.appRunning(d)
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
	v := AppFacts{Name: e.name, HeldBy: a.heldBy(e.name), Dependents: users.on(e), Problems: problem.Reasons(statustree.ProblemsBelow(e))}
	if def := e.defined.Load(); def != nil && def.app() != nil {
		d := def.app()
		rv := e.review()
		sums := rv.Approval.ExternalApp
		if sums == nil {
			sums = &trust.ExternalApp{}
		}
		v.FileFacts, v.Changes = fileFacts(d.File), rv.Changes
		v.RunningScript, v.Start, v.Stop = &ScriptFacts{d.Running, sums.Running}, &ScriptFacts{d.Start, sums.Start}, &ScriptFacts{d.Stop, sums.Stop}
	}
	d, p := e.state()
	if v.Trusted = p == nil; v.Trusted {
		var err error
		if v.Running, err = a.graph.externalApp(d.Name()).checks.Recent(d); err != nil {
			v.RunningError = err.Error()
		}
	}
	return v
}

type ExternalApp struct {
	name    string
	defined atomic.Pointer[externalAppDefinition]
	closed  atomic.Pointer[closedApp]
	running atomic.Pointer[bool]
	claims  atomic.Pointer[[]appClaim]
	keeper  *Actuator
	retrier *Actuator
	checks  apps.RunningChecks
	installationState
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

func (c *appRead) apply(g *graph) error {
	e := keep(g, newExternalApp(c.Name))
	if c.reopened(e) {
		e.closed.Store(nil)
	}
	e.running.Store(c.Running)
	return nil
}

func (c *appRead) reopened(e *ExternalApp) bool {
	return c.Running != nil && *c.Running && e.closed.Load() != nil && len(e.holders()) == 0
}

func (c *appRead) unchanged(g *graph) bool {
	e := g.externalApp(c.Name)
	was := e.running.Load()
	return !c.reopened(e) && (was == c.Running || was != nil && c.Running != nil && *was == *c.Running)
}

func (c *appRead) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.externalApp(c.Name)}
}

func newExternalApp(name string) *ExternalApp { return &ExternalApp{name: name} }

func (e *ExternalApp) bring(g *graph) {
	e.keeper = g.actuator("keep "+e.name+" open", keeping(e), said.T(said.Cmd("apps", "open", e.name)), func(ctx context.Context) error { return e.keepInLine(ctx, g.app) })
	e.retrier = e.keeper.onTheClock(time.Minute)
}

func (e *ExternalApp) components() []hookOwner { return []hookOwner{e.keeper, e.retrier} }

func (e *ExternalApp) keeping() *Hook { return e.keeper.hook }

func (e *ExternalApp) Name() string { return e.name }

func (e *ExternalApp) Below() []statustree.Node { return brought(e.keeper, e.retrier) }

func (*ExternalApp) called() string             { return "app" }
func (*ExternalApp) outcome() runstatus.Outcome { return runstatus.OutcomeFailed }

const appKey = "app:"

func (e *ExternalApp) Key() string { return appKey + e.Name() }

func (e *ExternalApp) describe(a *App, r *DependencyFacts) {
	v := e.view(a, dependents{})
	r.App = &v
}

func (e *ExternalApp) installedWhenNeeded(a *App) bool {
	return !Apps.Exists(a, e.name) && shippedApp(e.name) != nil
}

type savedExternalApp struct {
	Trust  *trust.Record `json:"trust,omitempty"`
	Closed *closedApp    `json:"closed,omitempty"`
}

func (e *ExternalApp) saved() any {
	v := savedExternalApp{Trust: e.trusted.Load(), Closed: e.closed.Load()}
	if v == (savedExternalApp{}) {
		return nil
	}
	return v
}

func (e *ExternalApp) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedExternalApp](states, key)
	e.trusted.Store(v.Trust)
	e.closed.Store(v.Closed)
	return err
}

type externalAppDefinition struct {
	listed          *listing
	unusable        *problem.Problem
	installedOnNeed bool
	streamsNeed     bool
}

func (d *externalAppDefinition) app() *apps.Definition {
	if d.unusable != nil || d.listed == nil {
		return nil
	}
	return &d.listed.x.(*appInstallation).Definition
}

func (e *ExternalApp) define(g *graph) {
	a := g.app
	def := &externalAppDefinition{installedOnNeed: e.installedWhenNeeded(a), streamsNeed: g.neededRunning(e)}
	var x Installation
	if def.listed, def.unusable = g.loaded(e, Apps); def.unusable == nil {
		x = def.listed.x
	}
	e.approve(a, x)
	e.defined.Store(def)
}

func (e *ExternalApp) unusable() *problem.Problem {
	switch d := e.defined.Load(); {
	case d == nil:
		return notLoaded()
	case d.unusable != nil:
		return d.unusable
	}
	return e.review().Problem
}

func (e *ExternalApp) Problems() []problem.Problem {
	var out []problem.Problem
	d, unusable := e.defined.Load(), e.unusable()
	if unusable != nil && (d == nil || !d.installedOnNeed) {
		out = append(out, blocks(e, *unusable))
	}
	if r := e.running.Load(); r != nil && !*r && e.streamsNeed() && len(e.holders()) == 0 {
		out = append(out, problem.Problem{What: said.T("the app " + e.name + " isn't running"), Fix: said.T(said.Cmd("apps", "open", e.name)), Severity: problem.Error})
	}
	return out
}

func (e *ExternalApp) watched(a *App) bool {
	return e.claimed() || e.closed.Load() != nil || e.streamsNeed() || a.keptOpen(e)
}

func (e *ExternalApp) streamsNeed() bool {
	d := e.defined.Load()
	return d != nil && d.streamsNeed
}

func (e *ExternalApp) claim(c *appsClaimed, off bool) { c.claim(e.name, off) }

var shippedWrites = userfiles.Writers{Apps: userfiles.Writer{Write: func(dir, name, from string, _ []byte, _ bool) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.CopyFS(filepath.Join(dir, name), os.DirFS(filepath.Dir(from))); err != nil {
		return "", err
	}
	return filepath.Join(dir, name, filepath.Base(from)), nil
}}}

func (a *App) installShipped(ctx context.Context, name string) error {
	t := shippedApp(name)
	if t == nil || Apps.Exists(a, name) {
		return nil
	}
	if _, _, err := a.InstallTemplate(ctx, shippedWrites, TemplatePlan{Name: name, Template: *t}, nil, io.Discard); err != nil {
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
	if vals, err := a.Settings(); err != nil || !vals.Bool("apps.keep-open") {
		return false
	}
	return slices.ContainsFunc(installed[keepsOpen](a.graph), func(n keepsOpen) bool { return n.keepsOpen(e) })
}

type runsWithApps interface {
	statustree.Node
	needsRunning(e *ExternalApp) bool
}

func (g *graph) neededRunning(e *ExternalApp) bool {
	return slices.ContainsFunc(installed[runsWithApps](g), func(n runsWithApps) bool { return n.needsRunning(e) })
}
