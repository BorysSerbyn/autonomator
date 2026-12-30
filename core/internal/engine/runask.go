package engine

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type runAsk struct {
	occ                  occurrence.Actual
	ctx                  context.Context
	dryRun               bool
	extra                string
	log                  io.Writer
	begun                chan struct{}
	done                 chan struct{}
	beginning, answering sync.Once
	recorded             func(ctx context.Context) error
	res                  *RunResult
	err, neverBegan      error
}

func newRunAsk(ctx context.Context, occ occurrence.Actual, dryRun bool, extra string, log io.Writer) *runAsk {
	return &runAsk{occ: occ, ctx: ctx, dryRun: dryRun, extra: extra, log: log, begun: make(chan struct{}), done: make(chan struct{})}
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
		q.beginning.Do(func() {
			q.neverBegan = err
			close(q.begun)
		})
		close(q.done)
	})
}

func (q *runAsk) wait(ctx context.Context) (*RunResult, error) {
	select {
	case <-q.done:
		if q.recorded != nil {
			_ = q.recorded(ctx)
		}
		return q.res, q.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (g *graph) asks(ctx context.Context, ask *runAsk) {
	now, name := time.Now(), ask.occ.Hook()
	if g.heard(ctx, whatsAskedFor, asking(aRun, now.Format(time.RFC3339Nano), now, ask.occ, ask)) == 0 {
		ask.answer(nil, errNotInstalled(name))
	}
}

func askedBy(j dispatch.Job) *runAsk {
	ask, _ := j.Ask.(*runAsk)
	return ask
}
