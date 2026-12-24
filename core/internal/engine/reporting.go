package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

const (
	watchingTheStatus        = "watch the status"
	notifyingOfStatusChanges = "notify of status changes"
)

var theStatus = wake{Trigger: Trigger{Stream: watchingTheStatus}, reads: In{Status: true}}

type Reporter struct {
	leafOfTheApp
	hook *Hook
}

const reporterKey = "reporter:"

func (r *Reporter) Key() string       { return reporterKey + r.Name() }
func (r *Reporter) Name() string      { return r.hook.Name }
func (r *Reporter) ownHooks() []*Hook { return []*Hook{r.hook} }

func (r *Reporter) ownHook(name string) *Hook {
	if name != r.hook.Name {
		return nil
	}
	return r.hook
}
func (r *Reporter) Verdict() statustree.Verdict {
	if p := r.hook.failure(); p != nil {
		p.Severity, p.Quiet = problem.Attention, true
		return statustree.Verdict{Problems: []problem.Problem{*p}}
	}
	return statustree.Verdict{}
}

type statusNotifier struct {
	*Reporter
	g *graph
}

func (*statusNotifier) Key() string { return reporterKey + notifyingOfStatusChanges }

func (r *statusNotifier) Below() []statustree.Node {
	if !r.g.app.failureNotifications() {
		return nil
	}
	return []statustree.Node{r.g.notifyTool()}
}

func (g *graph) reporters() []statustree.Node {
	return []statustree.Node{
		g.reporter("log status changes", func(c reporters.Change) []Notification {
			var out []Notification
			for _, line := range reporters.Logged(c.Was, c.Is) {
				out = append(out, logged(line))
			}
			return out
		}),
		&statusNotifier{g: g, Reporter: g.reporter(notifyingOfStatusChanges, func(c reporters.Change) []Notification {
			var out []Notification
			for _, n := range reporters.Told(c.Is, g.notifyTool().toldRed()) {
				if !n.Red || g.app.failureNotifications() {
					out = append(out, Notification{Notice: n})
				}
			}
			return out
		})},
	}
}

func (g *graph) reporter(name string, report func(reporters.Change) []Notification) *Reporter {
	return &Reporter{hook: newHook(name, theStatus, reporting, func(_ context.Context, _ dispatch.Due, submit func(Changes) error) error {
		for _, c := range g.judged.untold(name) {
			if err := submit(Changes{Notifications: report(c)}); err != nil {
				return err
			}
		}
		return nil
	})}
}
