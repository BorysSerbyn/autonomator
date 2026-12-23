package engine

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const (
	watchingTheStatus        = "watch the status"
	notifyingOfStatusChanges = "notify of status changes"
)

var theStatus = wake{Trigger{Stream: watchingTheStatus}, In{Status: true}}

func (g *graph) reporting(statuses streams.Lines) *graph {
	g.ownRuns = append(g.ownRuns, ownStream(watchingTheStatus, statuses))
	return g
}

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
	heard := &statusHeard{}
	g.hold(heard.reporter("log status changes", func(c statusChange) []Notification {
		var out []Notification
		for _, line := range reporters.Logged(c.Was, c.Is) {
			out = append(out, logged(line))
		}
		return out
	}))
	notifier := &statusNotifier{}
	notifier.Reporter = heard.reporter(notifyingOfStatusChanges, func(c statusChange) []Notification {
		var out []Notification
		for _, n := range reporters.Told(c.Is, g.notifyTool().toldRed()) {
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

type statusChange struct {
	Was *runstatus.Snapshot `json:"was,omitempty"`
	Is  *runstatus.Snapshot `json:"is"`
}

type statusHeard struct {
	mu   sync.Mutex
	id   string
	last statusChange
}

func (h *statusHeard) of(ev occurrence.Observed) (statusChange, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ev.ID != "" && ev.ID == h.id {
		return h.last, nil
	}
	var heard statusChange
	raw, err := json.Marshal(ev.Data)
	if err == nil {
		err = json.Unmarshal(raw, &heard)
	}
	if err == nil {
		h.id, h.last = ev.ID, heard
	}
	return heard, err
}

func (h *statusHeard) reporter(name string, report func(statusChange) []Notification) *Reporter {
	return &Reporter{hook: newHook(name, theStatus, reporting, func(_ context.Context, d dispatch.Due, submit func(Changes) error) error {
		for _, ev := range d.Occurrence.Observed() {
			heard, err := h.of(ev)
			if err != nil {
				return err
			}
			if err := submit(Changes{Notifications: report(heard)}); err != nil {
				return err
			}
		}
		return nil
	})}
}
