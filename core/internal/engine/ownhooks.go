package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type hookOwner interface {
	statustree.Node
	ownHooks() []*Hook
}

type underTheHead interface {
	statustree.Node
	belowTheApp()
}

type kindless struct{}

func (kindless) Kind() runstatus.Kind     { return runstatus.Kindless }
func (kindless) Target() runstatus.Target { return runstatus.Target{Action: "show-app"} }
func (kindless) Below() []statustree.Node { return nil }
func (kindless) Notifies() bool           { return false }
func (kindless) belowTheApp()             {}

type appsOwn struct{ hook *Hook }

func (appsOwn) Target() runstatus.Target      { return runstatus.Target{Action: "show-app"} }
func (appsOwn) Below() []statustree.Node      { return nil }
func (appsOwn) Notifies() bool                { return false }
func (n appsOwn) ownHooks() []*Hook           { return []*Hook{n.hook} }
func (n appsOwn) Problems() []problem.Problem { return failedRun(n.hook, problem.Attention) }
func (appsOwn) belowTheApp()                  {}

type gatherer struct {
	appsOwn
	severity problem.Severity
}

func newGatherer(h *Hook) *gatherer {
	return &gatherer{appsOwn: appsOwn{h}, severity: problem.Attention}
}

func (n *gatherer) Name() string                { return n.hook.Name }
func (*gatherer) Kind() runstatus.Kind          { return runstatus.KindGatherer }
func (n *gatherer) Problems() []problem.Problem { return failedRun(n.hook, n.severity) }
func (n *gatherer) unread() bool                { return n.hook.LastRun() == nil }

type work func(ctx context.Context, a *App) (did bool, err error)

func (w work) Run(ctx context.Context, a *App, _ dispatch.Due, note func(runstatus.Run)) {
	started := time.Now()
	if did, err := w(ctx, a); did || err != nil {
		note(taskOutcome(started, time.Now(), err))
	}
}

func (work) Missed(*App, dispatch.Due, time.Duration) {}

func task(do func(ctx context.Context, a *App) error) work {
	return func(ctx context.Context, a *App) (bool, error) { return true, do(ctx, a) }
}

func newReactor(name, hears string, action Runner) *Hook {
	t := onStream(hears)
	t.Newest = true
	return newHook(name, t, action, false)
}

type stateReacting interface {
	statustree.Node
	react(ctx context.Context, a *App) (did bool, err error)
}

func newStateReactor(name string, of stateReacting) *Hook {
	return newReactor(name, changesTo(statustree.Key(of)), work(of.react))
}

func changesTo(key string) string { return "changes to " + key }
