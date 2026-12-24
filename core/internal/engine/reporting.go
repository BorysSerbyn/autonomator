package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
func (r *Reporter) Verdict() statustree.Verdict {
	if p := r.hook.failure(); p != nil {
		p.Severity, p.Quiet = problem.Attention, true
		return statustree.Verdict{Problems: []problem.Problem{*p}}
	}
	return statustree.Verdict{}
}

type statusNotifier struct {
	*Reporter
	links
}

func (*statusNotifier) Key() string                { return reporterKey + notifyingOfStatusChanges }
func (r *statusNotifier) Below() []statustree.Node { return r.links.Below() }

func (g *graph) holdReporters() {
	g.hold(reporter("log status changes", func(c statusChange) []Notification {
		var out []Notification
		for _, line := range reporters.Logged(c.was, c.is) {
			out = append(out, logged(line))
		}
		return out
	}))
	notifier := &statusNotifier{}
	notifier.Reporter = reporter(notifyingOfStatusChanges, func(c statusChange) []Notification {
		var out []Notification
		for _, n := range reporters.Told(c.is, g.notifyTool().toldRed()) {
			if !n.Red || g.app.failureNotifications() {
				out = append(out, Notification{Notice: n})
			}
		}
		return out
	})
	notifier = g.hold(notifier).(*statusNotifier)
	var below []edge
	if g.app.failureNotifications() {
		below = append(below, edge{to: g.notifyTool()})
	}
	notifier.link(below)
}

type statusChange struct{ was, is *runstatus.Snapshot }

func (c statusChange) data() map[string]any { return map[string]any{"change": c} }

func reporter(name string, report func(statusChange) []Notification) *Reporter {
	return &Reporter{hook: newHook(name, theStatus, reporting, func(_ context.Context, d dispatch.Due, submit func(Changes) error) error {
		for _, ev := range d.Occurrence.Observed() {
			if change, ok := ev.Data["change"].(statusChange); ok {
				if err := submit(Changes{Notifications: report(change)}); err != nil {
					return err
				}
			}
		}
		return nil
	})}
}
