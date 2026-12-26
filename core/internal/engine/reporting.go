package engine

import (
	"context"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const watchingTheStatus = "watch the status"

type telling func(c reporters.Change) []Notification

type Reporter struct {
	keptRuns
	g    *graph
	tell telling
}

func (g *graph) reporter(of thing, name string, tell telling) {
	of.owned().owns(&Reporter{newRuns(name), g, tell})
}

var theStatus = []Trigger{{Stream: watchingTheStatus}}

func (*Reporter) Triggers() []Trigger { return theStatus }

func (*Reporter) inALoop() *runstatus.Element { return nil }

func (r *Reporter) Act(context.Context, dispatch.Due) (err error) {
	started, told := time.Now(), false
	for _, c := range r.g.judged.untold(r.hook) {
		var ms []Mutation
		for _, n := range r.tell(c) {
			ms, told = append(ms, n), true
		}
		if err = r.g.loop.apply(ms...); err != nil {
			break
		}
	}
	return r.g.ended(r, started, told, err)
}

func logStatusChanges(c reporters.Change) (lines []Notification) {
	for _, line := range reporters.Logged(c.Was, c.Is) {
		lines = append(lines, logged(line))
	}
	return lines
}

func (n *notifyTool) tellStatusChanges(c reporters.Change) (notices []Notification) {
	for _, notice := range reporters.Told(c.Is, n.told()) {
		if !notice.Red || n.g.app.failureNotifications() {
			notices = append(notices, Notification{Notice: notice})
		}
	}
	return notices
}
