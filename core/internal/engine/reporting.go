package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const watchingTheStatus = "watch the status"

type reporting[T any] func(c reporters.Change) []T

type Reporter[T any] struct {
	keptRuns
	g      *graph
	report reporting[T]
	tell   func(...T) error
}

func (g *graph) reporter[T any](of thing, name string, report reporting[T], tell func(...T) error) {
	of.owned().owns(&Reporter[T]{newRuns(name), g, report, tell})
}

var theStatus = []Trigger{{Stream: watchingTheStatus}}

func (*Reporter[T]) Triggers() []Trigger { return theStatus }

func (*Reporter[T]) inALoop() *runstatus.Element { return nil }

func (r *Reporter[T]) Act(context.Context, dispatch.Due) (err error) {
	started, told := time.Now(), false
	for _, c := range r.g.judged.untold(r.hook) {
		news := r.report(c)
		told = told || len(news) > 0
		if err = r.tell(news...); err != nil {
			break
		}
	}
	return r.g.ended(r, started, told, err)
}

func linesOf(c reporters.Change) []string { return reporters.Logged(c.Was, c.Is) }

func logLines(lines ...string) error {
	for _, line := range lines {
		logf("%s", line)
	}
	return nil
}

func (g *graph) noticesOf(c reporters.Change) (notices []Notification) {
	for _, notice := range reporters.Told(c.Is, g.notifyTool().told()) {
		if !notice.Red || g.app.failureNotifications() {
			notices = append(notices, Notification{notice})
		}
	}
	return notices
}

func (g *graph) notify(notices ...Notification) error {
	ms := make([]Mutation, len(notices))
	for i, n := range notices {
		ms[i] = n
	}
	return g.loop.apply(ms...)
}
