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
	what   request
	run    *runAsk
	change *askedChange
}

type request string

const (
	aRun             request = "run"
	aChange          request = "a change"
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

func (r request) about(n looper.Keyed) looper.FromOutside {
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
	occ       occurrence.Actual
	ctx       context.Context
	isOver    context.CancelFunc
	dryRun    bool
	extra     string
	log       io.Writer
	run       *automationRun
	begun     chan struct{}
	done      chan struct{}
	beginning sync.Once
	answering sync.Once
	res       *RunResult
	err       error
}

func newRunAsk(ctx context.Context, occ occurrence.Actual, dryRun bool, extra string, log io.Writer) *runAsk {
	ask := &runAsk{occ: occ, dryRun: dryRun, extra: extra, log: log, begun: make(chan struct{}), done: make(chan struct{})}
	ask.ctx, ask.isOver = context.WithCancel(ctx)
	return ask
}

func (q *runAsk) asked() ask { return ask{what: aRun, run: q} }

func (q *runAsk) begins() { q.beginning.Do(func() { close(q.begun) }) }

func (q *runAsk) answer(res *RunResult, err error) {
	if q == nil {
		return
	}
	q.answering.Do(func() {
		q.res, q.err = res, err
		close(q.done)
		q.begins()
		q.isOver()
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

func (q *runAsk) neverBegan() error {
	select {
	case <-q.done:
		if q.run == nil || q.run.started.IsZero() {
			return q.err
		}
	default:
	}
	return nil
}

func (g *graph) says(ctx context.Context, evs []looper.Event) error {
	return errors.Join(g.Heard(ctx, evs...)(ctx), g.OnceBuilt(ctx))
}
