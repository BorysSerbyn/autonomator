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
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type appInstallation struct{ d apps.ExternalApp }

func (x *appInstallation) Name() string                   { return x.d.Name }
func (x *appInstallation) Path() string                   { return x.d.Path }
func (x *appInstallation) Description() string            { return x.d.Description }
func (x *appInstallation) Source() string                 { return x.d.Source }
func (x *appInstallation) Settings() []settings.Setting   { return nil }
func (x *appInstallation) Store() Store                   { return Apps }
func (x *appInstallation) Section() string                { return Apps.Name() }
func (x *appInstallation) secretPrefix() string           { return Apps.Noun() }
func (x *appInstallation) secrets() []programs.Secret     { return nil }
func (x *appInstallation) Dependencies(*App) Dependencies { return nil }
func (x *appInstallation) turnOn(*App) (TurnOn, error)    { return TurnOn{}, nil }

func (x *appInstallation) approval(*App) (trust.Approval, error) {
	sums := map[string]string{}
	for what, path := range map[string]string{"running": x.d.Running, "start": x.d.Start, "stop": x.d.Stop} {
		sum, err := programs.Checksum(path)
		if err != nil {
			return trust.Approval{}, fmt.Errorf("its %s script can't be read: %w", what, err)
		}
		sums[what] = sum
	}
	return trust.Approval{ExternalApp: &trust.ExternalApp{Running: sums["running"], Start: sums["start"], Stop: sums["stop"],
		Description: programs.ChecksumText(x.d.Source)}}, nil
}

type appStore struct{ place }

func (s *appStore) load(l Layout) ([]Installation, []Broken, error) {
	set, err := read.Apps(l.Apps())
	return folderLoad(set, err, func(d apps.ExternalApp) Installation { return &appInstallation{d: d} })
}

func (s *appStore) add(a *App, w userfiles.Writers, name, from string, replace bool) (string, error) {
	return a.AddExternalApp(w, name, from, replace)
}

func (s *appStore) writer(w userfiles.Writers) userfiles.Writer { return w.Apps }

func (s *appStore) Read(t *templates.Template, path, text string) error {
	d, err := read.App(t.Name, text)
	if err != nil {
		return err
	}
	t.Describe(d.Description)
	t.Executables = []string{programs.Beside(path, d.Running), programs.Beside(path, d.Start), programs.Beside(path, d.Stop)}
	return nil
}

func (s *appStore) holder(g *graph, name string) owner {
	d := ExternalApp{name}
	return g.hold(d.called()+":"+name, func() Node { return d.object() }).(owner)
}

func (s *appStore) forget(a *App, name string) error { return a.forgetHolds(name) }

func (s *appStore) installFix(name string) said.Text { return appInstallFix(name) }

func ExternalAppInstallation(d apps.ExternalApp) Installation { return &appInstallation{d: d} }

func (a *App) AddExternalApp(w userfiles.Writers, name, from string, replace bool) (string, error) {
	return addFolder(a, w.Apps, Apps, name, from, replace)
}

func (a *App) ExternalApps() ([]apps.ExternalApp, []Broken, error) {
	installations, broken, err := a.installed(Apps)
	var out []apps.ExternalApp
	for _, x := range installations {
		out = append(out, x.(*appInstallation).d)
	}
	return out, broken, err
}

func (a *App) FindExternalApp(name string) (apps.ExternalApp, error) {
	x, err := a.find(Apps, name)
	if err != nil {
		return apps.ExternalApp{}, err
	}
	return x.(*appInstallation).d, nil
}

const scriptTimeout = 30 * time.Second

var appWait, appPoll = 20 * time.Second, 250 * time.Millisecond

func (a *App) installedApp(name string, what said.Text) (apps.ExternalApp, error) {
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
	if running, err := a.running.Check(ctx, d); err != nil || running {
		return wrapApp(name, err)
	}
	if err := d.RunScript(ctx, d.Start, scriptTimeout); err != nil {
		return fmt.Errorf("%s's start script failed: %w", name, err)
	}
	if !a.awaitApp(ctx, d, true) {
		return fmt.Errorf("%s isn't running: its running script didn't say so within %s of its start script", name, appWait)
	}
	return nil
}

func (a *App) appScriptsTrusted(d apps.ExternalApp) error {
	if _, p := a.notTrusted(ExternalAppInstallation(d)); p != nil {
		return (&problem.Problem{What: said.T(d.Name+" ", p.What), Fix: p.Fix}).Err()
	}
	return nil
}

func (a *App) appRunning(d apps.ExternalApp) bool {
	if a.appScriptsTrusted(d) != nil {
		return false
	}
	running, err := a.running.Recent(d)
	return err == nil && running
}

func (a *App) awaitApp(ctx context.Context, d apps.ExternalApp, running bool) bool {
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

func (e ExternalApp) state(a *App) (apps.ExternalApp, *problem.Problem, said.Text) {
	x, p := a.loaded(Apps, e.name)
	if p != nil {
		return apps.ExternalApp{}, p, said.Text{}
	}
	why, p := a.graph.externalApp(e.name).trustState()
	return x.(*appInstallation).d, p, why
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

func (e ExternalApp) view(a *App, users dependents) AppFacts {
	v := AppFacts{Name: e.name, HeldBy: a.heldBy(e.name), Dependents: users.on(e)}
	x, p := a.loaded(Apps, e.name)
	if x != nil {
		d := x.(*appInstallation).d
		rv, err := a.graph.externalApp(e.name).review()
		sums := rv.Approval.ExternalApp
		if sums == nil {
			sums = &trust.ExternalApp{}
		}
		v.Path, v.Description, v.Changes = d.Path, d.Description, rv.Changes
		v.RunningScript, v.Start, v.Stop = &ScriptFacts{d.Running, sums.Running}, &ScriptFacts{d.Start, sums.Start}, &ScriptFacts{d.Stop, sums.Stop}
		v.Untrusted, p = rv.state(TrustCommand(x), err)
	}
	v.Trusted = p == nil
	if p != nil && !e.installedWhenNeeded(a) {
		v.Problem, v.Fix = said.T("it ", p.What), p.Fix
	}
	if p := a.reopenFailure(e.name); p != nil {
		v.ReopenFailed, v.ReopenFix = p.What, p.Fix
	}
	if v.Trusted {
		var err error
		if v.Running, err = a.running.Recent(x.(*appInstallation).d); err != nil {
			v.RunningError = err.Error()
		}
	}
	return v
}

type ExternalApp struct{ name string }

func (e ExternalApp) Name() string           { return e.name }
func (ExternalApp) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }

func (ExternalApp) outcome() runstatus.Outcome { return runstatus.OutcomeFailed }
func (ExternalApp) called() string             { return "app" }

func (e ExternalApp) describe(a *App, r *DependencyFacts) {
	v := e.view(a, dependents{})
	r.App = &v
}

func (e ExternalApp) installedWhenNeeded(a *App) bool {
	return !Apps.Exists(a, e.name) && shippedApp(e.name) != nil
}

type externalAppObject struct {
	def     ExternalApp
	defined atomic.Pointer[externalAppDefinition]
	closed  atomic.Pointer[closedApp]
	stopped atomic.Pointer[bool]
	installationState
}

type savedExternalApp struct {
	Trust  *trust.Record `json:"trust,omitempty"`
	Closed *closedApp    `json:"closed,omitempty"`
}

func (o *externalAppObject) saved() any {
	v := savedExternalApp{Trust: o.trusted.Load(), Closed: o.closed.Load()}
	if v.Trust == nil && v.Closed == nil {
		return nil
	}
	return v
}

func (o *externalAppObject) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedExternalApp](states, key)
	o.trusted.Store(v.Trust)
	o.closed.Store(v.Closed)
	return err
}

type externalAppDefinition struct {
	unusable        *problem.Problem
	installedOnNeed bool
}

func (e ExternalApp) object() object { return &externalAppObject{def: e} }

func (o *externalAppObject) Name() string             { return o.def.name }
func (o *externalAppObject) Target() runstatus.Target { return o.def.Target() }
func (o *externalAppObject) Key() string              { return objectKey(o.def) }
func (o *externalAppObject) Below() []Node            { return nil }
func (o *externalAppObject) definition() Dependency   { return o.def }

func (o *externalAppObject) define(a *App) {
	x, p := a.loaded(Apps, o.def.name)
	if x != nil {
		o.approve(a, x)
	}
	o.defined.Store(&externalAppDefinition{unusable: p, installedOnNeed: o.def.installedWhenNeeded(a)})
}

func (o *externalAppObject) unusable() *problem.Problem {
	if d := o.defined.Load(); d != nil && d.unusable != nil {
		return d.unusable
	}
	_, p := o.trustState()
	return p
}

func (o *externalAppObject) Problems() []problem.Problem {
	d := o.defined.Load()
	if d == nil {
		return nil
	}
	var out []problem.Problem
	if unusable := o.unusable(); unusable != nil && !d.installedOnNeed {
		p := *unusable
		p.What, p.Blocks = said.T("the app "+o.def.name+" ", unusable.What), true
		out = append(out, p)
	}
	if stopped := o.stopped.Load(); stopped != nil && *stopped {
		out = append(out, problem.Problem{What: said.T("the app " + o.def.name + " isn't running"), Fix: said.T(said.Cmd("apps", "open", o.def.name)), Severity: problem.Error})
	}
	if p := o.reopenFailure(); p != nil {
		out = append(out, *p)
	}
	return out
}

func (e ExternalApp) Resolve(ctx context.Context, a *App, off bool, c claim) (func(), error) {
	if off {
		return a.hold(ctx, e.name, c)
	}
	if err := a.installShipped(ctx, e.name); err != nil {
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
