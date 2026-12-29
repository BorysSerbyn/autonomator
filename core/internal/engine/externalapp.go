package engine

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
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

const (
	scriptTimeout = 30 * time.Second
	broughtWithin = 3 * time.Minute
)

var appWait, appPoll = 20 * time.Second, 250 * time.Millisecond

func (e *ExternalApp) keepInLine(*App) task {
	running, wants := e.wanted()
	was := e.isRunning()
	if !wants || e.claimed() && was != nil && *was == running {
		return task{}
	}
	return task{do: func(ctx context.Context) error {
		if err := e.g.run(ctx, e.checker); err != nil {
			return err
		}
		if is := e.isRunning(); !sameValue(was, is) || is == nil || *is == running {
			return nil
		}
		if err := e.bring(ctx, running); err != nil {
			return err
		}
		_ = e.g.run(ctx, e.checker)
		return nil
	}}
}

func (e *ExternalApp) bring(ctx context.Context, running bool) error {
	def, p := e.trustedDefinition()
	if p != nil {
		return (&problem.Problem{What: said.T("the app "+e.name+" ", p.What), Fix: p.Fix}).Err()
	}
	d := def.Definition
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
	return true, closed != nil && closed.WasRunning || len(e.keptOpenFor()) > 0
}

func (e *ExternalApp) trustedDefinition() (*appDefinition, *problem.Problem) {
	is := evaluating.Now(e.file)
	if is.unusable != nil {
		return nil, is.unusable
	}
	return is.def, nil
}

func (e *ExternalApp) await(ctx context.Context, d apps.Definition, running bool) bool {
	deadline := time.Now().Add(appWait)
	for {
		if now, err := d.IsRunning(ctx); err == nil && now == running {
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

func (e *ExternalApp) described(is *statustree.Status, file fileSays[appDefinition], running *runningRead, claims *pointers[appClaim]) DependencyFacts {
	v := AppFacts{Name: e.name, HeldBy: holdersIn(claims), Problems: problem.Reasons(statustree.Reaching(is)),
		Trusted: file.unusable == nil, Running: running.says(true), Changes: file.changes}
	if v.Trusted {
		v.RunningError = running.unknown()
	}
	if d := file.def; d != nil {
		script := func(path string) *ScriptFacts { return &ScriptFacts{path, d.Checksums[path]} }
		v.FileFacts = fileFacts(d.File)
		v.RunningScript, v.Start, v.Stop = script(d.Running), script(d.Start), script(d.Stop)
	}
	return DependencyFacts{App: &v}
}

func (e *ExternalApp) view(users dependents) AppFacts {
	v := *whatItSays(e).App
	v.Dependents = users.on(e)
	return v
}

type ExternalApp struct {
	installedWith[appDefinition, *appDefinition]
	closed  value[closedApp]
	running value[runningRead]
	claims  value[pointers[appClaim]]
	keeper  *Actuator
}

const appsEvery = 30 * time.Second

var appRetry = 5 * time.Minute

type runningRead struct {
	running bool
	unread  string
	at      time.Time
}

func (r runningRead) Same(as runningRead) bool {
	return r.running == as.running && r.unread == as.unread
}

func (r *runningRead) answered() bool { return r != nil && r.unread == "" }

func (r *runningRead) says(running bool) bool { return r.answered() && r.running == running }

func (r *runningRead) unknown() string {
	if r == nil {
		return "it hasn't been checked yet"
	}
	return r.unread
}

func (e *ExternalApp) isRunning() *bool {
	if r := e.running.Load(); r.answered() {
		return &r.running
	}
	return nil
}

func found(is *runningRead) ownChange[*ExternalApp] {
	return func(e *ExternalApp) error {
		if is.says(true) && len(e.holders()) == 0 {
			e.closed.Store(nil)
		}
		e.running.Store(is)
		return nil
	}
}

func newExternalApp(name string) *ExternalApp {
	e := &ExternalApp{}
	e.store, e.name = Apps, name
	return e
}

func (*ExternalApp) dropLogs() error { return nil }

func (e *ExternalApp) Implies() desired.Says { return itself(e, e.claimed()) }

const answerStands = 2 * time.Minute

func (e *ExternalApp) read(ctx context.Context, _ *App, _ dispatch.Job) (ownChange[*ExternalApp], error) {
	def, p := e.trustedDefinition()
	if p != nil {
		return found(nil), nil
	}
	running, err := def.IsRunning(ctx)
	now := time.Now()
	if err == nil {
		return found(&runningRead{running: running, at: now}), nil
	}
	if last := e.running.Load(); last.answered() && now.Sub(last.at) < answerStands {
		return nil, nil
	}
	return found(&runningRead{unread: err.Error(), at: now}), err
}

func (e *ExternalApp) dueChecks() []Hook {
	if _, p := e.trustedDefinition(); p == nil && e.running.Load() == nil {
		return []Hook{e.checker}
	}
	return nil
}

func (*ExternalApp) called() string { return "app" }

const appKey = "app:"

func (e *ExternalApp) Key() string { return appKey + e.Name() }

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

func (e *ExternalApp) judged(file fileSays[appDefinition], running *runningRead, claims *pointers[appClaim], hooks hooksGo) statustree.Verdict {
	v := file.judgedOf(e)
	if file.neverInstalled && shippedApp(e.name) != nil {
		v.Problems = nil
	}
	v.Outcome, v.Offers = runstatus.OutcomeFailed, &statustree.Offer{Of: appOffer{e.Key(), e.name, running.says(false), len(holdersIn(claims)) > 0}}
	return hooks.shownIn(v)
}

type appOffer struct {
	key, name    string
	closed, held bool
}

func (o appOffer) missing() bool { return o.closed && !o.held }

func (o appOffer) neededBy(what string) problem.Problem {
	return problem.Problem{What: said.T(what + " needs the app " + o.name + " running, and it isn't"), Fix: said.T(said.Cmd("apps", "open", o.name)), Severity: problem.Error}
}

func (e *ExternalApp) mayBeKeptOpenFor() (by []statustree.Node) {
	for n := range installed[keepsOpen](e.g) {
		if hasBelow(n, line{e, false}) {
			by = append(by, n)
		}
	}
	return by
}

func (e *ExternalApp) keptOpenFor() (by []statustree.Node) {
	if !e.g.app.Settings().Bool("apps.keep-open") {
		return nil
	}
	for n := range installed[keepsOpen](e.g) {
		if n.keepsOpen(e) {
			by = append(by, n)
		}
	}
	return by
}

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
