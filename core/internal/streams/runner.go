package streams

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const (
	liveUp         = time.Minute
	MaxLiveBackoff = 5 * time.Minute
)

type Runner struct {
	Under                 context.Context
	Awake                 func() bool
	AwakePoll, MinBackoff time.Duration
	Log                   func(format string, args ...any)
	StreamLog             func(stream string) Log
	Change                func(stream string, r Read)
	Ended                 func(stream string)

	mu      sync.Mutex
	running map[string]*running
	stopped bool
	runs    sync.WaitGroup
}

type Run struct {
	Stream Stream
	Key    any
}

type running struct {
	cancel context.CancelFunc
	key    any
}

func (r *Runner) Running(name string) (key any, runs bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if is := r.running[name]; is != nil {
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
	r.cancels(run.Stream.Name)
	if r.running == nil {
		r.running = map[string]*running{}
	}
	ctx, cancel := context.WithCancel(r.Under)
	r.running[run.Stream.Name] = &running{cancel: cancel, key: run.Key}
	r.Log("stream %s: starting", run.Stream.Name)
	r.runs.Go(func() { r.live(ctx, run.Stream) })
}

func (r *Runner) End(name string) {
	r.mu.Lock()
	r.cancels(name)
	r.mu.Unlock()
	r.Ended(name)
}

func (r *Runner) cancels(name string) {
	if is := r.running[name]; is != nil {
		r.Log("stream %s: stopping", name)
		is.cancel()
		delete(r.running, name)
	}
}

func (r *Runner) Stop() {
	r.mu.Lock()
	r.stopped = true
	for name, run := range r.running {
		run.cancel()
		delete(r.running, name)
	}
	r.mu.Unlock()
	r.runs.Wait()
}

func (r *Runner) awake(ctx context.Context) bool {
	for !r.Awake() {
		if !sleepCtx(ctx, r.AwakePoll) {
			return false
		}
	}
	return true
}

func (r *Runner) live(ctx context.Context, stream Stream) {
	backoff := r.MinBackoff
	for {
		if !r.awake(ctx) {
			return
		}
		lines, err := stream.Open()
		started := time.Now()
		if err == nil {
			r.Change(stream.Name, Read{At: started, Started: true})
			err = r.readLive(ctx, stream, lines, r.StreamLog(stream.Name).Cursor(), func(reading Read) { r.Change(stream.Name, reading) })
			if err == nil {
				err = errors.New("it ended")
			}
			if unstarted := (NotStarted{}); !errors.As(err, &unstarted) {
				err = fmt.Errorf("it stopped: %w", err)
			}
		}
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) >= liveUp {
			backoff = r.MinBackoff
			r.Log("stream %s: %v; starting it again", stream.Name, err)
			r.Change(stream.Name, Read{At: time.Now(), Worked: true})
		} else {
			r.Change(stream.Name, Read{At: time.Now(), Failed: said.TextOf(err)})
		}
		if !sleepCtx(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, MaxLiveBackoff)
	}
}

func (r *Runner) readLive(ctx context.Context, stream Stream, lines Lines, cursor string, read func(Read)) error {
	undeclared := stream.undeclared(r.Log)
	var unread Read
	readIt := func() {
		if len(unread.Events) > 0 || unread.Cursor != nil {
			unread.At = time.Now()
			read(unread)
			unread = Read{}
		}
	}
	skipped := func(err error) {
		readIt()
		if ctx.Err() == nil {
			read(Read{At: time.Now(), Failed: said.TextOf(err)})
		}
	}
	lw := &lineWriter{fn: func(raw []byte) {
		ev, c, err := ParseLine(raw, time.Now())
		switch {
		case err != nil:
			skipped(fmt.Errorf("skipped a line it printed: %w", err))
		case c != nil:
			unread.Cursor = c
			readIt()
		case ev != nil && undeclared.keep(*ev):
			readIt()
			ev.Stream = stream.Name
			unread.Events = []occurrence.Observed{*ev}
		}
	}, skipped: skipped, caughtUp: readIt, max: stream.lineCap()}
	err := lines(ctx, cursor, lw)
	lw.flush()
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
