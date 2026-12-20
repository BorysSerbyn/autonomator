package engine

import (
	"context"
	"io"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type runAsk struct {
	ctx                  context.Context
	dryRun               bool
	extra                string
	log                  io.Writer
	begun                chan struct{}
	done                 chan struct{}
	beginning, answering sync.Once
	res                  *RunResult
	err                  error
}

func newRunAsk(ctx context.Context, dryRun bool, extra string, log io.Writer) *runAsk {
	return &runAsk{ctx: ctx, dryRun: dryRun, extra: extra, log: log, begun: make(chan struct{}), done: make(chan struct{})}
}

func askedBy(d dispatch.Due) *runAsk {
	ask, _ := d.Run.(*runAsk)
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
