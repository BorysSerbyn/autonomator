package engine

import (
	"cmp"
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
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
	taken                bool
	looks                context.Context
	looked               context.CancelFunc
	beginning, answering sync.Once
	recorded             func(ctx context.Context) error
	res                  *RunResult
	err, neverBegan      error
}

func newRunAsk(ctx context.Context, occ occurrence.Actual, dryRun bool, extra string, log io.Writer) *runAsk {
	return &runAsk{occ: occ, ctx: ctx, dryRun: dryRun, extra: extra, log: log, begun: make(chan struct{}), done: make(chan struct{})}
}

func (q *runAsk) begin() {
	if q != nil {
		q.beginning.Do(func() { close(q.begun) })
	}
}

func (q *runAsk) onceLooked(ctx context.Context, waits func()) bool {
	if q == nil || q.looks == nil || q.looks.Err() != nil {
		return true
	}
	defer q.looked()
	waits()
	select {
	case <-q.looks.Done():
		return true
	case <-ctx.Done():
		return false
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
		if q.recorded != nil && !errors.Is(q.err, ErrStopped) {
			_ = q.recorded(ctx)
		}
		return q.res, q.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (g *graph) asks(ctx context.Context, ask *runAsk) {
	now, name := time.Now(), ask.occ.Hook()
	_ = g.sequencer.OnceBuilt(ctx)
	n := g.automation(name)
	if n == nil {
		ask.answer(nil, errNotInstalled(name))
		return
	}
	if !n.isReady() {
		ask.looks, ask.looked = context.WithCancel(ask.ctx)
		g.sequencer.Going.Go(func() {
			defer ask.looked()
			n.triesFirst(ask.looks)
		})
	}
	asked := asking(aRun, now.Format(time.RFC3339Nano), now, ask.occ, ask)
	heard := g.sequencer.Heard(ctx, sequencer.Event{Stream: whatsAskedFor, Says: &asked})
	if err := heard(ctx); ctx.Err() == nil && (err != nil || !ask.taken) {
		ask.answer(nil, cmp.Or(err, errNotInstalled(name)))
	}
}
