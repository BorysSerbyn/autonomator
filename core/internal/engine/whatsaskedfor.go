package engine

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const whatsAskedFor looper.Stream[ask] = "what's asked for"

type ask struct {
	what request
	run  *runAsk
}

type request string

const (
	aRun             request = "run"
	aCheck           request = "a check"
	itsFiles         request = "its files"
	theUsage         request = "its usage"
	theModels        request = "what it serves"
	whatIsOutdated   request = "what it has read for how it was set up before"
	whatsLeftToSetUp request = "what's left to set up"
)

func (r request) to[T statustree.Node](things ...T) (evs []looper.Event) {
	for _, n := range things {
		evs = append(evs, whatsAskedFor.SayingOf(n, ask{what: r}))
	}
	return evs
}

func (r request) about(n statustree.Node) looper.FromOutside {
	return whatsAskedFor.Only(string(r), func(_ string, is ask) bool { return is.what == r }).About(n)
}

var aRunOfIt = whatsAskedFor.Only(string(aRun), func(hook string, is ask) bool { return is.what == aRun && is.run.occ.Hook() == hook })

var ErrStopped = errors.New("stopped on request")

type RunResult struct {
	ID      string
	Inputs  map[string]any
	Agent   *llm.Result
	Program *programs.Execution
	Note    string
	Line    string
}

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

func (q *runAsk) asked() ask { return ask{what: aRun, run: q} }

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

func (g *graph) says(ctx context.Context, evs []looper.Event) error {
	return errors.Join(g.Heard(ctx, evs...)(ctx), g.OnceBuilt(ctx))
}
