package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
)

const watchingTheStatus = "watch the status"

type news struct {
	notices []reporters.Notice
	lines   []string
}

type reporting func(c reporters.Change) news

type Reporter struct {
	appHookRuns
	report reporting
}

func (g *graph) reporter(of thing, name string, report reporting) {
	of.tendedBy().add(&Reporter{g.runsOfHook(name), report})
}

var theStatus = []Trigger{{Stream: watchingTheStatus}}

func (*Reporter) Triggers() []Trigger { return theStatus }

func (r *Reporter) Act(context.Context, dispatch.Due) (err error) {
	started, told := time.Now(), false
	for _, c := range r.g.judged.untold(r.hook) {
		n := r.report(c)
		told = told || len(n.lines)+len(n.notices) > 0
		for _, line := range n.lines {
			logf("%s", line)
		}
		ms := make([]Mutation, len(n.notices))
		for i, notice := range n.notices {
			ms[i] = Notification{notice}
		}
		if err = r.g.loop.apply(ms...); err != nil {
			break
		}
	}
	return r.ended(started, told, err)
}

func toLog(c reporters.Change) news { return news{lines: reporters.Logged(c.Was, c.Is)} }

func (g *graph) toNotify(c reporters.Change) news {
	return news{notices: slices.DeleteFunc(reporters.Told(c.Is, g.notifyTool().told()), func(n reporters.Notice) bool { return n.Red && !g.app.failureNotifications() })}
}
