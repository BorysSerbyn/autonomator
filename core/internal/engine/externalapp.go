package engine

import (
	"context"
	"fmt"
	"io"
	"slices"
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
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
)

type appDefinition struct {
	apps.Definition
	Approval trust.Approval
}

func (x *appDefinition) Store() Store                      { return Apps }
func (x *appDefinition) Section() string                   { return Apps.Name() }
func (x *appDefinition) secrets() []programs.Secret        { return nil }
func (x *appDefinition) turnOn(*App) (TurnOn, error)       { return TurnOn{}, nil }
func (x *appDefinition) approved() (trust.Approval, error) { return x.Approval, nil }

func appApproval(d apps.Definition) trust.Approval {
	return trust.Approval{ExternalApp: &trust.ExternalApp{Running: d.Checksums[d.Running], Start: d.Checksums[d.Start], Stop: d.Checksums[d.Stop],
		Description: programs.ChecksumText(d.Source())}}
}

type appStore struct{ place }

func (x *appDefinition) executables() map[string]string { return x.Checksums }

func (s *appStore) read(l Layout, name string) (Definition, error) {
	return approvedApp(apps.ReadIn(s.dir(l), name))
}

func (x *appDefinition) placed(l Layout, staged string) (Installation, error) {
	return approvedApp(apps.Placed(Apps.folder(l), x.Definition, staged))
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

func (x *appDefinition) define(ctx context.Context, a *App, staged string, replace bool, _ io.Writer) (Defined, error) {
	_, err := a.written(ctx, x, staged, replace)
	return Defined{Path: Apps.file(a.Layout, x.Name())}, err
}

func (x *appDefinition) stage(l Layout) (string, error) {
	return apps.Stage(Apps.folder(l), x.Definition)
}

func (x *appDefinition) write(l Layout, staged string) error {
	return apps.Write(Apps.folder(l), x.Definition, staged)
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

func (s *appStore) node(name string) definedByFile { return newExternalApp(name) }

func (s *appStore) installFix(name string) said.Text { return appInstallFix(name) }

const scriptTimeout = 30 * time.Second

var appWait, appPoll = 20 * time.Second, 250 * time.Millisecond

func (e *ExternalApp) keepInLine(*App) task {
	running, wants := e.wanted()
	is := e.running.Load()
	if !wants || is != nil && *is == running {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		if is == nil {
			if err := e.g.run(ctx, e.checker); err != nil || e.running.Load() != nil {
				return err
			}
		}
		if err := e.bring(ctx, running); err != nil {
			return err
		}
		return e.g.run(ctx, e.checker)
	}}
}

func (e *ExternalApp) bring(ctx context.Context, running bool) error {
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

func (e *ExternalApp) wanted() (running, wants bool) {
	closed := e.closed.Load()
	switch {
	case len(e.holders()) > 0:
		return false, true
	case e.used():
		return true, true
	case blocking(e) != nil:
		return false, false
	}
	return true, closed != nil && closed.WasRunning || len(e.neededBy()) > 0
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
	if i := slices.IndexFunc(list, func(t templates.Template) bool { return formStore(t) == Apps && t.Name == name }); i >= 0 {
		return &list[i]
	}
	return nil
}

func (e *ExternalApp) view(users dependents) AppFacts {
	v := AppFacts{Name: e.name, HeldBy: e.holders(), Dependents: users.on(e), Problems: problem.Reasons(statustree.Reaching(e))}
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
	installedWith[appDefinition, *appDefinition]
	closed  value[closedApp]
	running value[bool]
	needing value[pointers[keepsOpen]]
	claims  value[pointers[appClaim]]
	keeper  *Actuator
	checks  apps.RunningChecks
}

const appsEvery = 30 * time.Second

var appRetry = 5 * time.Minute

func found(running *bool) ownChange[*ExternalApp] {
	return func(e *ExternalApp) error {
		if running != nil && *running && len(e.holders()) == 0 {
			e.closed.Store(nil)
		}
		e.running.Store(running)
		return nil
	}
}

func newExternalApp(name string) *ExternalApp {
	e := &ExternalApp{}
	e.store, e.name = Apps, name
	return e
}

func (*ExternalApp) dropLogs() error { return nil }

func (e *ExternalApp) Implies() []string { return itself(e, e.claimed()) }

func (e *ExternalApp) read(ctx context.Context, _ *App, j dispatch.Job) (ownChange[*ExternalApp], error) {
	var running *bool
	if def, p := e.trustedDefinition(); p == nil && (byHand(j) || e.watched()) {
		r, err := e.checks.Check(ctx, def.Definition)
		if err != nil {
			return nil, err
		}
		running = &r
	}
	return found(running), nil
}

func (*ExternalApp) called() string             { return "app" }
func (*ExternalApp) outcome() runstatus.Outcome { return runstatus.OutcomeFailed }

const appKey = "app:"

func (e *ExternalApp) Key() string { return appKey + e.Name() }

func (e *ExternalApp) describe(_ *App, r *DependencyFacts) {
	v := e.view(dependents{})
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
	app          *ExternalApp
	closed, held bool
}

func (o appOffer) missing() bool { return o.closed && !o.held }

func (o appOffer) neededBy(what string) problem.Problem {
	return problem.Problem{What: said.T(what + " needs the app " + o.app.name + " running, and it isn't"), Fix: said.T(said.Cmd("apps", "open", o.app.name)), Severity: problem.Error}
}

func (e *ExternalApp) Offers() any {
	r := e.running.Load()
	return appOffer{e, r != nil && !*r, len(e.holders()) > 0}
}

func (e *ExternalApp) watched() bool {
	return e.claimed() || e.closed.Load() != nil || e.needed() || len(e.neededBy()) > 0
}

func (e *ExternalApp) neededBy() []keepsOpen { return e.needing.Load().each() }

func (e *ExternalApp) heedsNeed(_ context.Context, a *App, _ tryAgain) (ownChange[*ExternalApp], error) {
	is := a.whatKeepsOpen(e)
	return func(e *ExternalApp) error {
		if len(e.neededBy()) == 0 && len(is) > 0 {
			e.running.Store(nil)
		}
		return e.needing.holds(is)
	}, nil
}

func (e *ExternalApp) needMoved(part string) bool {
	switch n := e.g.exists.At(part).(type) {
	case nil:
		return false
	case keepsOpen:
		return slices.Contains(e.neededBy(), n) != (e.g.app.keepsAppsOpen() && n.keepsOpen(e))
	}
	return !slices.Equal(e.g.app.whatKeepsOpen(e), e.neededBy())
}

func (e *ExternalApp) needed() bool { return e.g.neededRunning(e) }

func (a *App) installShipped(ctx context.Context, name string) error {
	t := shippedApp(name)
	if t == nil || a.graph.at(Apps, name) != nil {
		return nil
	}
	if _, err := a.installTemplateNamed(ctx, templateInstallAct{ID: t.ID, As: name}, io.Discard); err != nil {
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

func (a *App) keepsAppsOpen() bool { return a.Settings().Bool("apps.keep-open") }

func (a *App) whatKeepsOpen(e *ExternalApp) (by []keepsOpen) {
	if !a.keepsAppsOpen() {
		return nil
	}
	for _, n := range installed[keepsOpen](a.graph) {
		if n.keepsOpen(e) {
			by = append(by, n)
		}
	}
	return by
}

type runsWithApps interface {
	statustree.Node
	needsRunning(e *ExternalApp) bool
}

func (g *graph) neededRunning(e *ExternalApp) bool {
	return slices.ContainsFunc(installed[runsWithApps](g), func(n runsWithApps) bool { return n.needsRunning(e) })
}
