package engine

import (
	"context"
	"encoding/json"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const watchingTheStatus = "watch the status"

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
}

type statusChange struct {
	Was *runstatus.Status `json:"was,omitempty"`
	Is  *runstatus.Status `json:"is"`
}

func newReporter(name string, report func(statusChange) []Notification) *Reporter {
	t := onStream(watchingTheStatus)
	t.Newest = true
	return &Reporter{component{newHook(name, t, func(_ context.Context, d dispatch.Due, submit func(Changes) error) error {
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
	}, false)}}
}
