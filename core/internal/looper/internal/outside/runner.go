package outside

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
)

const (
	upOnceRunFor = time.Minute
	MaxBackoff   = 5 * time.Minute
)

type Source func(ctx context.Context, tell func(sequencer.Event)) error

type Run struct {
	Stream string
	Key    any
	Open   func() (Source, error)
}

type Went struct {
	At              time.Time
	Started, Worked bool
	Failed          error
}

type Runner struct {
	Under      context.Context
	UntilAwake func(ctx context.Context) bool
	MinBackoff time.Duration
	Log        func(format string, args ...any)
	Tells      func(ev sequencer.Event)
	Went       func(stream string, how Went)
	Ended      func(stream string)

	mu      sync.Mutex
	running map[string]*running
	stopped bool
	runs    sync.WaitGroup
}

type running struct {
	cancel context.CancelFunc
	key    any
}

type neverStarted struct{ error }

func NeverStarted(why error) error { return neverStarted{why} }

func (n neverStarted) Unwrap() error { return n.error }

func (r *Runner) Running(stream string) (key any, runs bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if is := r.running[stream]; is != nil {
		return is.key, true
	}
	return nil, false
}

func (r *Runner) Names() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Sorted(maps.Keys(r.running))
}

func (r *Runner) Start(run Run) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return
	}
	r.cancels(run.Stream)
	if r.running == nil {
		r.running = map[string]*running{}
	}
	ctx, cancel := context.WithCancel(r.Under)
	r.running[run.Stream] = &running{cancel: cancel, key: run.Key}
	r.Log("stream %s: starting", run.Stream)
	r.runs.Go(func() { r.keepsUp(ctx, run) })
}

func (r *Runner) End(stream string, key any) {
	r.mu.Lock()
	is := r.running[stream]
	if is == nil || is.key != key {
		r.mu.Unlock()
		return
	}
	r.cancels(stream)
	r.mu.Unlock()
	r.Ended(stream)
}

func (r *Runner) cancels(stream string) {
	if is := r.running[stream]; is != nil {
		r.Log("stream %s: stopping", stream)
		is.cancel()
		delete(r.running, stream)
	}
}

func (r *Runner) Stop() {
	r.mu.Lock()
	r.stopped = true
	for stream, run := range r.running {
		run.cancel()
		delete(r.running, stream)
	}
	r.mu.Unlock()
	r.runs.Wait()
}

func (r *Runner) keepsUp(ctx context.Context, run Run) {
	backoff := r.MinBackoff
	for r.UntilAwake(ctx) {
		ran, err := r.runsOnce(ctx, run)
		if ctx.Err() != nil {
			return
		}
		if ran >= upOnceRunFor {
			backoff = r.MinBackoff
			r.Log("stream %s: %v; starting it again", run.Stream, err)
			r.Went(run.Stream, Went{At: time.Now(), Worked: true})
		} else {
			r.Went(run.Stream, Went{At: time.Now(), Failed: err})
		}
		if !waits(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, MaxBackoff)
	}
}

func (r *Runner) runsOnce(ctx context.Context, run Run) (ran time.Duration, why error) {
	source, err := run.Open()
	if err != nil {
		return 0, err
	}
	started := time.Now()
	r.Went(run.Stream, Went{At: started, Started: true})
	stillUp := time.AfterFunc(upOnceRunFor, func() { r.Went(run.Stream, Went{At: time.Now()}) })
	defer stillUp.Stop()
	if err = source(ctx, r.Tells); err == nil {
		err = errors.New("it ended")
	}
	if !errors.As(err, new(neverStarted)) {
		err = fmt.Errorf("it stopped: %w", err)
	}
	return time.Since(started), err
}

func waits(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
