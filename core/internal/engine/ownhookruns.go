package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (g *graph) run(ctx context.Context, hooks ...Hook) error {
	jobs := make([]dispatch.Job, len(hooks))
	for i, h := range hooks {
		jobs[i] = dispatch.Job{Why: occurrence.Of(h.Name(), occurrence.Manual)}
	}
	return g.disp.Awaiting(jobs...)(ctx)
}

func runsInMemory(hook string) keptRuns {
	return keptRuns{hook, archive.InMemory(archive.Keep[history.Entry]{Newest: 3})}
}

func (f *flow[In, Out]) failure() *problem.Problem {
	if !f.failed() {
		return nil
	}
	p := f.fails
	p.What = said.T("can't " + f.hook + ": " + f.LastRun().Reason)
	return &p
}

func (f *flow[In, Out]) record(run runstatus.Run) {
	if err := f.g.writer.apply(&ranOwn{f, run}); err != nil {
		logf("%s: its run can't be recorded: %v", f.hook, err)
	}
}

type hookHangs struct {
	hook string
	does bool
}

func (c *hookHangs) apply(g *graph) error {
	for _, n := range all[thing](g) {
		t := n.tendedBy()
		if !slices.ContainsFunc(t.hooks, func(h appHook) bool { return h.Name() == c.hook }) {
			continue
		}
		var hang []string
		for _, h := range t.hooks {
			if h.Name() == c.hook && c.does || h.Name() != c.hook && t.hangs(h.Name()) {
				hang = append(hang, h.Name())
			}
		}
		return t.hanging.holds(hang)
	}
	return nil
}

func (g *graph) hangs(hook string, does bool) {
	if err := g.writer.apply(&hookHangs{hook, does}); err != nil {
		logf("%s: %v", hook, err)
	}
}

type ranOwn struct {
	hook interface {
		file(e history.Entry) (history.Entry, error)
	}
	run runstatus.Run
}

func (c *ranOwn) apply(*graph) error {
	_, err := c.hook.file(history.Entry{Run: c.run})
	return err
}
