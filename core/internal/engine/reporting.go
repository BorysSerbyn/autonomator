package engine

import (
	"context"
	"encoding/json"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const watchingTheStatus = "watch the status"

var theStatus = wake{Trigger{Stream: watchingTheStatus}, In{Status: true}}

func (g *graph) reporting(statuses streams.Lines) *graph {
	g.ownRuns = append(g.ownRuns, ownStream(watchingTheStatus, statuses))
	return g
}

func (g *graph) holdReporters(definitions) {
	g.hold(newReporter("log status changes", func(c statusChange) []Notification {
		var out []Notification
		for _, line := range reporters.Logged(c.Was, c.Is) {
			out = append(out, logged(line))
		}
		return out
	}))
	g.hold(newReporter("notify of status changes", func(c statusChange) []Notification {
		var out []Notification
		for _, n := range reporters.Told(c.Is) {
			out = append(out, Notification{Notification: n.Notification, Problem: n.Problem, Recovered: n.Recovered})
		}
		return out
	}))
	for name, tell := range map[string]func(was, is *runstatus.Status) []notifications.Notification{
		"tell how catch-ups ended": reporters.CaughtUp,
		"tell of updates":          reporters.Updated,
	} {
		r := newReporter(name, func(c statusChange) []Notification {
			var out []Notification
			for _, n := range tell(c.Was, c.Is) {
				out = append(out, Notification{Notification: n})
			}
			return out
		})
		r.every = true
		g.hold(r)
	}
}

type statusChange struct {
	Was *runstatus.Status `json:"was,omitempty"`
	Is  *runstatus.Status `json:"is"`
}

func newReporter(name string, report func(statusChange) []Notification) *Reporter {
	return &Reporter{component: component{newHook(name, theStatus.of(name, reporting), func(_ context.Context, d dispatch.Due, submit func(Changes) error) error {
		for _, ev := range d.Occurrence.Observed() {
			var heard statusChange
			raw, err := json.Marshal(ev.Data)
			if err == nil {
				err = json.Unmarshal(raw, &heard)
			}
			if err != nil {
				return err
			}
			if err := submit(Changes{Notifications: report(heard)}); err != nil {
				return err
			}
		}
		return nil
	})}}
}
