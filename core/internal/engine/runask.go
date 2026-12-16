package engine

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type runAsk struct {
	ctx                  context.Context
	dryRun               bool
	log                  io.Writer
	begun                chan struct{}
	done                 chan struct{}
	beginning, answering sync.Once
	res                  *RunResult
	err                  error
}

func newRunAsk(ctx context.Context, dryRun bool, log io.Writer) *runAsk {
	return &runAsk{ctx: ctx, dryRun: dryRun, log: log, begun: make(chan struct{}), done: make(chan struct{})}
}

func askedBy(d dispatch.Due) *runAsk {
	ask, _ := d.Asked.(*runAsk)
	return ask
}

func (q *runAsk) shows(occ occurrence.Actual) bool {
	return (q == nil || !q.dryRun) && !occ.CatchesUp()
}

func (q *runAsk) begin() {
	if q != nil {
		q.beginning.Do(func() { close(q.begun) })
	}
}

func (q *runAsk) answer(res *RunResult, err error) {
	if q == nil {
		return
	}
	q.answering.Do(func() {
		q.res, q.err = res, err
		q.begin()
		close(q.done)
	})
}

func (q *runAsk) wait(ctx context.Context) (*RunResult, error) {
	select {
	case <-q.done:
		return q.res, q.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (n *automation) Run(ctx context.Context, a *App, d dispatch.Due, note func(runstatus.Run)) *runstatus.Run {
	ask := askedBy(d)
	o := RunOptions{Occurrence: d.Occurrence, QueuedAt: d.QueuedAt, StaleAfter: d.Occurrence.At().Add(d.Staleness), Log: logWriter{n.name}}
	if ask != nil {
		var cancel context.CancelCauseFunc
		ctx, cancel = context.WithCancelCause(ctx)
		defer cancel(nil)
		defer context.AfterFunc(ask.ctx, func() { cancel(context.Cause(ask.ctx)) })()
		o.DryRun, o.Log = ask.dryRun, ask.log
		ask.begin()
	}
	x, err := a.Runnable(n.name)
	var res *RunResult
	var run *runstatus.Run
	if err == nil {
		logf("%s: running %s", n.name, d.Occurrence.ForText())
		res, run, err = a.run(ctx, x, o, note)
	}
	switch {
	case errors.Is(err, ErrStopped):
		logf("%s: stopped", n.name)
	case err != nil:
		logf("%s: failed: %v", n.name, err)
	default:
		logf("%s: done [%s]", n.name, res.Line)
	}
	ask.answer(res, err)
	return run
}
