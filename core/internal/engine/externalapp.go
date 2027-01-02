package engine

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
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

func (x *appDefinition) coming(*App) coming {
	e := newExternalApp(x.Name())
	return coming{Installation: x, says: func(_ context.Context, is *statustree.Status, _ []dependsOn) DependencyFacts {
		return e.described(is, fileSays[appDefinition]{def: x, unusable: notTrustedYet}, nil, nil)
	}}
}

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

func (x *appDefinition) define(ctx context.Context, a *App, how howDefined, _ io.Writer) (Defined, error) {
	_, err := a.written(ctx, x, how.Staged, how.Replace)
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

func (s *appStore) installFix(name string) said.Text {
	return said.T(said.CmdFrom("apps", "app", "add", name))
}

const (
	scriptTimeout = 30 * time.Second
	broughtWithin = 3 * time.Minute
)

var appWait, appPoll = 20 * time.Second, 250 * time.Millisecond

type appGoal struct {
	matters       bool
	open, seemsSo bool
	def           *appDefinition
	unusable      *problem.Problem
	triedAnewFor  whatNeedsIt
}

type whatNeedsIt struct {
	keptOpen    []bool
	lastClaimed *time.Time
}

func (e *ExternalApp) shouldBe(keptOpen evaluating.Input[[]bool]) evaluating.Function[appGoal] {
	unlessClaimed := evaluating.Each(&e.claims, func(claims *pointers[appClaim]) []evaluating.Input[[]bool] {
		if len(claims.each()) > 0 {
			return nil
		}
		return []evaluating.Input[[]bool]{keptOpen}
	})
	return evaluating.Of6(e.file, &e.claims, &e.closed, &e.running, unlessClaimed, &e.neededSince, func(file fileSays[appDefinition], claims *pointers[appClaim], closed *closedApp, running *runningRead, each [][]bool, needed *time.Time) appGoal {
		kept := slices.Concat(each...)
		claimed, open := len(claims.each()) > 0, len(holdersIn(claims)) == 0
		if !claimed && (!running.answered() || file.unusable != nil || !slices.Contains(kept, true) && (closed == nil || !closed.WasRunning)) {
			return appGoal{}
		}
		return appGoal{true, open, running.says(open), file.def, file.unusable, whatNeedsIt{kept, needed}}
	})
}

func (e *ExternalApp) comesInLine(*App) toOutside {
	goal := e.goal.Load()
	if goal == nil || !goal.matters {
		return toOutside{}
	}
	return doing(func(ctx context.Context) error {
		if p := goal.unusable; p != nil {
			return (&problem.Problem{What: said.T("the app "+e.name+" ", p.What), Fix: p.Fix}).Err()
		}
		is, err := e.asksWhetherItRuns(ctx, goal.def.Definition)
		if err != nil || is.running == goal.open {
			return err
		}
		return e.bring(ctx, goal.def.Definition, goal.open)
	})
}

func (e *ExternalApp) bring(ctx context.Context, d apps.Definition, running bool) error {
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
	closed  state.Value[closedApp]
	running state.Value[runningRead]
	claims  state.Value[pointers[appClaim]]
	goal    state.NamedValue[appGoal]
	decider *Controller
	keeper  *Actuator
}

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

func found(is *runningRead) ownChange[*ExternalApp] {
	return func(w state.Write, e *ExternalApp) error {
		if is.says(true) && len(e.holders()) == 0 {
			e.closed.Store(w, nil)
		}
		e.running.Store(w, is)
		return nil
	}
}

func newExternalApp(name string) *ExternalApp {
	e := &ExternalApp{}
	e.store, e.name = Apps, name
	return e
}

func (e *ExternalApp) Implies() desired.Says { return itself(e, e.claimed()) }

const answerStands = 2 * time.Minute

func (e *ExternalApp) read(ctx context.Context, _ *App, _ sequencer.Fired) (ownChange[*ExternalApp], error) {
	def, p := e.trustedDefinition()
	if p != nil {
		return found(nil), nil
	}
	is, err := e.asksWhetherItRuns(ctx, def.Definition)
	if is == e.running.Load() {
		return nil, nil
	}
	return found(is), err
}

func (e *ExternalApp) asksWhetherItRuns(ctx context.Context, d apps.Definition) (*runningRead, error) {
	running, err := d.IsRunning(ctx)
	now := time.Now()
	if err == nil {
		return &runningRead{running: running, at: now}, nil
	}
	if last := e.running.Load(); last.answered() && now.Sub(last.at) < answerStands {
		return last, nil
	}
	return &runningRead{unread: err.Error(), at: now}, err
}

func (e *ExternalApp) isToBeRead() bool {
	_, p := e.trustedDefinition()
	return p == nil && (e.running.Load() == nil || e.waitsToBeReadAgain())
}

func isAnAppToBeRead(n thing) bool {
	e, is := n.(*ExternalApp)
	return is && e.isToBeRead()
}

func (e *ExternalApp) mayHaveJustMoved() bool { return time.Since(e.keeper.lastRan().ended) < appWait }

func (e *ExternalApp) waitsToBeReadAgain() bool {
	return e.goal.Load().isUnmet() && e.mayHaveJustMoved() && e.keeper.whyFailed() == ""
}

func (g *graph) readsOpenedApps(ctx context.Context) error {
	var opened []thing
	for e := range all[*ExternalApp](g) {
		if e.waitsToBeReadAgain() {
			opened = append(opened, e)
		}
	}
	return g.follows(ctx, aCheck.to(opened...))
}

func (is *appGoal) isUnmet() bool { return is != nil && is.matters && !is.seemsSo }

func (*ExternalApp) called() string { return "app" }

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

func (e *ExternalApp) restore(w state.Write, states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedExternalApp](states, key)
	e.keep(w, v.savedInstallation)
	e.closed.Store(w, v.Closed)
	return err
}

func (e *ExternalApp) judged(file fileSays[appDefinition], running *runningRead, claims *pointers[appClaim], with *comesWithTheApp, hooks hooksGo) statustree.Verdict {
	v := file.judgedOf(e)
	if file.neverInstalled && with.app(e.name) != nil {
		v.Problems = nil
	}
	v.Offers = &statustree.Offer{Of: appOffer{e.Key(), e.name, running.says(false), len(holdersIn(claims)) > 0}}
	return hooks.shownIn(v)
}

func (a *App) installShipped(ctx context.Context, name string) error {
	t := a.graph.theApp().comesWith.Load().app(name)
	if t == nil || a.graph.at(Apps, name) != nil {
		return nil
	}
	if _, err := a.installTemplateNamed(ctx, templateInstallAct{ID: t.ID, As: name}, io.Discard); err != nil {
		return err
	}
	if err := a.trustNow(Apps.key(name)); err != nil {
		return err
	}
	logf("apps: installed %s from %s", name, t.ID)
	return nil
}
