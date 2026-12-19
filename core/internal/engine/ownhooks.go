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

type gatherer struct {
	hook     *Hook
	severity problem.Severity
}

func newGatherer(h *Hook) *gatherer { return &gatherer{hook: h, severity: problem.Attention} }

func (n *gatherer) Name() string                { return n.hook.Name }
func (*gatherer) Kind() runstatus.Kind          { return runstatus.KindGatherer }
func (*gatherer) Target() runstatus.Target      { return runstatus.Target{Action: "show-app"} }
func (*gatherer) Below() []statustree.Node      { return nil }
func (*gatherer) Notifies() bool                { return false }
func (n *gatherer) Problems() []problem.Problem { return failedRun(n.hook, n.severity) }
func (n *gatherer) unread() bool                { return n.hook.LastRun() == nil }

type task func(ctx context.Context, a *App) error

func (t task) Run(ctx context.Context, a *App, _ dispatch.Due, note func(runstatus.Run)) {
	started := time.Now()
	err := t(ctx, a)
	note(taskOutcome(started, time.Now(), err))
}

func (task) Missed(*App, dispatch.Due, time.Duration) {}

type reaction func(ctx context.Context, a *App) (acted bool, err error)

func (r reaction) Run(ctx context.Context, a *App, _ dispatch.Due, note func(runstatus.Run)) {
	started := time.Now()
	if acted, err := r(ctx, a); acted || err != nil {
		note(taskOutcome(started, time.Now(), err))
	}
}

func (reaction) Missed(*App, dispatch.Due, time.Duration) {}

func newReactor(name, hears string, action Runner) *Hook {
	t := onStream(hears)
	t.Newest = true
	return newHook(name, t, action, false)
}

func newStateReactor(name string, of statustree.Node, action reaction) *Hook {
	return newReactor(name, changesTo(statustree.Key(of)), action)
}

func changesTo(key string) string { return "changes to " + key }
