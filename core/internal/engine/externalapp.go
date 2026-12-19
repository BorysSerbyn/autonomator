package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func (a *App) openApp(ctx context.Context, name string) error {
	d, err := a.installedApp(name, said.T("it needs the app "+name))
	if err != nil {
		return err
	}
	if err := a.appScriptsTrusted(d); err != nil {
		return err
	}
	err = a.startApp(ctx, d)
	a.appOpened(name, err)
	return err
}

func (a *App) startApp(ctx context.Context, d apps.Definition) error {
	if running, err := a.running.Check(ctx, d); err != nil || running {
		return wrapApp(d.Name(), err)
	}
	if err := d.RunScript(ctx, d.Start, scriptTimeout); err != nil {
		return fmt.Errorf("%s's start script failed: %w", d.Name(), err)
	}
	if !a.awaitApp(ctx, d, true) {
		return fmt.Errorf("%s isn't running: its running script didn't say so within %s of its start script", d.Name(), appWait)
	}
	return nil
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
	running, err := a.running.Recent(d)
	return err == nil && running
}

func (a *App) awaitApp(ctx context.Context, d apps.Definition, running bool) bool {
	deadline := time.Now().Add(appWait)
	for {
		if now, err := a.running.Check(ctx, d); err == nil && now == running {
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

func wrapApp(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", name, err)
}

func (a *App) heldBy(name string) []string { return a.claimsOn(name).Holders() }

func heldText(name string, by []string) string {
	return name + " held closed by " + strings.Join(by, ", ")
}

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
		if v.Running, err = a.running.Recent(d); err != nil {
			v.RunningError = err.Error()
		}
	}
	return v
}

type ExternalApp struct {
	name       string
	defined    atomic.Pointer[externalAppDefinition]
	closed     atomic.Pointer[closedApp]
	reading    atomic.Pointer[appReading]
	openFailed atomic.Pointer[openFailure]
	keeping    *Hook
	installationState
}

const (
	checkingApps = "check the apps"
	appsEvery    = 30 * time.Second
)

var appRetry = 5 * time.Minute

type appReading struct {
	KeptOpen, StreamsNeed bool
	Running               *bool
}

type appRead struct {
	Name    string
	Reading *appReading
}

func (c *appRead) Apply(g *graph) error {
	keep(g, newExternalApp(c.Name)).reading.Store(c.Reading)
	return nil
}

func (c *appRead) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.externalApp(c.Name)}
}

func newExternalApp(name string) *ExternalApp {
	e := &ExternalApp{name: name}
	e.keeping = newStateReactor("keep "+name+" open", e, e.keepOpen)
	return e
}

func (e *ExternalApp) ownHooks() []*Hook { return []*Hook{e.keeping} }

func (e *ExternalApp) Name() string           { return e.name }
func (*ExternalApp) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (*ExternalApp) Below() []statustree.Node { return nil }

func (*ExternalApp) outcome() runstatus.Outcome { return runstatus.OutcomeFailed }
func (*ExternalApp) Kind() runstatus.Kind       { return runstatus.KindApp }

func (e *ExternalApp) describe(a *App, r *DependencyFacts) {
	v := e.view(a, dependents{})
	r.App = &v
}

func (e *ExternalApp) installedWhenNeeded(a *App) bool {
	return !Apps.Exists(a, e.name) && shippedApp(e.name) != nil
}

type savedExternalApp struct {
	Trust      *trust.Record `json:"trust,omitempty"`
	Closed     *closedApp    `json:"closed,omitempty"`
	OpenFailed *openFailure  `json:"openFailed,omitempty"`
}

func (e *ExternalApp) saved() any {
	v := savedExternalApp{Trust: e.trusted.Load(), Closed: e.closed.Load(), OpenFailed: e.openFailed.Load()}
	if v == (savedExternalApp{}) {
		return nil
	}
	return v
}

func (e *ExternalApp) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedExternalApp](states, key)
	e.trusted.Store(v.Trust)
	e.closed.Store(v.Closed)
	e.openFailed.Store(v.OpenFailed)
	return err
}

type externalAppDefinition struct {
	listed          *listing
	unusable        *problem.Problem
	installedOnNeed bool
}

func (d *externalAppDefinition) app() *apps.Definition {
	if d.unusable != nil || d.listed == nil {
		return nil
	}
	return &d.listed.x.(*appInstallation).Definition
}

func (e *ExternalApp) define(g *graph) {
	a := g.current()
	def := &externalAppDefinition{installedOnNeed: e.installedWhenNeeded(a)}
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
	if r := e.reading.Load(); r != nil && r.StreamsNeed && r.Running != nil && !*r.Running {
		out = append(out, problem.Problem{What: said.T("the app " + e.name + " isn't running"), Fix: said.T(said.Cmd("apps", "open", e.name)), Severity: problem.Error})
	}
	if failed := e.openFailed.Load(); failed != nil {
		out = append(out, problem.Problem{What: said.T("the app "+e.name+" couldn't be opened: ", failed.Why), Fix: said.T(said.Cmd("apps", "open", e.name)), Severity: problem.Error})
	}
	return append(out, failedRun(e.keeping, problem.Attention)...)
}

func (e *ExternalApp) retryLater() bool {
	failed := e.openFailed.Load()
	return failed != nil && time.Since(failed.At) < appRetry
}

func (e *ExternalApp) resolve(ctx context.Context, a *App, off bool, c claim) (func(), error) {
	if off {
		return a.hold(ctx, e.name, c)
	}
	if err := a.installShipped(ctx, e.name); err != nil {
		a.appOpened(e.name, err)
		return nil, err
	}
	release, err := use(ctx, a, e.name)
	if err != nil {
		return nil, err
	}
	if err := a.openApp(ctx, e.name); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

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

type openFailure struct {
	Why said.Text `json:"why"`
	At  time.Time `json:"at"`
}

type appOpenFailed struct {
	Name   string
	Failed *openFailure
}

func (c *appOpenFailed) changed(g *graph) []statustree.Node {
	return []statustree.Node{g.externalApp(c.Name)}
}

func (c *appOpenFailed) Apply(g *graph) error {
	keep(g, newExternalApp(c.Name)).openFailed.Store(c.Failed)
	return nil
}

func (a *App) appOpened(name string, err error) {
	var failed *openFailure
	if err != nil {
		logf("apps: %s couldn't be opened: %v", name, err)
		failed = &openFailure{Why: openWhy(name, err), At: time.Now()}
	} else if a.graph.externalApp(name).openFailed.Load() == nil {
		return
	}
	if err := a.change(&appOpenFailed{Name: name, Failed: failed}); err != nil {
		logf("apps: %s: %v", name, err)
	}
}

func (e *ExternalApp) keepOpen(ctx context.Context, a *App) (bool, error) {
	if e.closed.Load() != nil {
		unguard, ok := a.claimsOn(e.name).TryGuard()
		if !ok {
			return false, nil
		}
		failed := e.openFailed.Load()
		a.reopenUnheld(ctx, e.name)
		unguard()
		return e.closed.Load() == nil || e.openFailed.Load() != failed, nil
	}
	r := e.reading.Load()
	switch {
	case r == nil:
		return false, nil
	case !r.KeptOpen || r.Running != nil && *r.Running:
		failed := e.openFailed.Load() != nil
		a.appOpened(e.name, nil)
		return failed, nil
	case e.retryLater() || blocking(e) != nil:
		return false, nil
	}
	release, err := e.resolve(ctx, a, false, claim{})
	if err != nil {
		return true, nil
	}
	release()
	running := true
	return true, a.change(&appRead{Name: e.name, Reading: &appReading{KeptOpen: r.KeptOpen, StreamsNeed: r.StreamsNeed, Running: &running}})
}
