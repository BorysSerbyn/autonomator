package streams

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

const (
	pollCheck      = 5 * time.Second
	liveUp         = time.Minute
	MaxLiveBackoff = 5 * time.Minute
)

type Runner struct {
	Under                         context.Context
	Awake                         func() bool
	Slept                         func(since time.Time) bool
	Settle, AwakePoll, MinBackoff time.Duration
	Log                           func(format string, args ...any)
	Heard                         func(stream string, evs []occurrence.Observed)
	State                         func(stream string) StreamState
	StreamLog                     func(stream string) Log
	Change                        func(stream string, r Read) (fresh []occurrence.Observed)
	Ended                         func(stream string)

	mu      sync.Mutex
	running map[string]*running
	stopped bool
	runs    sync.WaitGroup
}

type Run struct {
	Stream Stream
	Key    string
}

type running struct {
	cancel context.CancelFunc
	key    string
}

func (r *Runner) Running(name string) (key string, runs bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if is := r.running[name]; is != nil {
		return is.key, true
	}
	return "", false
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
	r.Log("stream %s: starting (%s)", run.Stream.Name, run.Stream.Mode)
	r.runs.Go(func() {
		if run.Stream.Mode == ModeLive {
			r.live(ctx, run)
		} else {
			r.poll(ctx, run)
		}
	})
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

func (r *Runner) poll(ctx context.Context, run Run) {
	stream := run.Stream
	var last time.Time
	if ws := r.State(stream.Name); ws.LastPollAt != nil {
		last = *ws.LastPollAt
	}
	for {
		checked := time.Now()
		for !last.IsZero() && wallSince(last) < stream.Interval {
			if !sleepCtx(ctx, min(stream.Interval-wallSince(last), pollCheck)) {
				return
			}
			if r.Slept(checked) {
				r.Log("stream %s: the computer woke up; polling once the network is back", stream.Name)
				if !sleepCtx(ctx, r.Settle) {
					return
				}
			}
			checked = time.Now()
		}
		if !r.awake(ctx) {
			return
		}
		cursor := r.StreamLog(stream.Name).Cursor()
		lines, err := stream.Open()
		var evs []occurrence.Observed
		if err == nil {
			evs, cursor, err = r.readPoll(ctx, stream, lines, cursor)
		}
		last = time.Now()
		if ctx.Err() != nil {
			return
		}
		reading := Read{Cursor: &cursor, Polled: true, Worked: true, Events: evs}
		if err != nil {
			reading = Read{Failed: said.TextOf(err)}
		}
		r.handle(stream, reading)
	}
}

func (r *Runner) live(ctx context.Context, run Run) {
	stream := run.Stream
	backoff := r.MinBackoff
	for {
		if !r.awake(ctx) {
			return
		}
		lines, err := stream.Open()
		started := time.Now()
		if err == nil {
			r.Change(stream.Name, Read{At: started, Started: true})
			err = r.readLive(ctx, stream, lines, r.StreamLog(stream.Name).Cursor(), func(reading Read) { r.handle(stream, reading) })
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
			r.handle(stream, Read{Failed: said.TextOf(err)})
		}
		if !sleepCtx(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, MaxLiveBackoff)
	}
}

func (r *Runner) readPoll(ctx context.Context, stream Stream, lines Lines, cursor string) ([]occurrence.Observed, string, error) {
	ctx, cancel := context.WithTimeout(ctx, stream.Timeout)
	defer cancel()
	out := &limited{max: MaxPollOutput}
	err := lines(ctx, cursor, out)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, cursor, fmt.Errorf("its poll took longer than %s (its timeout)", stream.Timeout)
	}
	if err != nil {
		return nil, cursor, err
	}
	if out.over {
		return nil, cursor, fmt.Errorf("it printed more than %d MiB in one poll", MaxPollOutput>>20)
	}
	now := time.Now()
	var events []occurrence.Observed
	next := cursor
	undeclared := r.undeclared(stream)
	for i, raw := range bytes.Split(out.buf.Bytes(), []byte("\n")) {
		ev, c, err := ParseLine(raw, now)
		if err != nil {
			return nil, cursor, fmt.Errorf("line %d: %w", i+1, err)
		}
		if c != nil {
			next = *c
		}
		if ev != nil && undeclared.keep(*ev) {
			ev.Stream = stream.Name
			events = append(events, *ev)
		}
	}
	return events, next, nil
}

func (r *Runner) readLive(ctx context.Context, stream Stream, lines Lines, cursor string, read func(Read)) error {
	undeclared := r.undeclared(stream)
	var unread Read
	readIt := func() {
		if len(unread.Events) > 0 || unread.Cursor != nil {
			read(unread)
			unread = Read{}
		}
	}
	skipped := func(err error) {
		readIt()
		if ctx.Err() == nil {
			read(Read{Failed: said.TextOf(err)})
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

type undeclared struct {
	stream Stream
	log    func(format string, args ...any)
	logged map[string]bool
}

func (r *Runner) undeclared(stream Stream) *undeclared {
	return &undeclared{stream: stream, log: r.Log, logged: map[string]bool{}}
}

func (u *undeclared) keep(ev occurrence.Observed) bool {
	if u.stream.Events.Prints(ev.Type) {
		return true
	}
	if !u.logged[ev.Type] {
		u.logged[ev.Type] = true
		u.log("stream %s: dropped its %s events: it doesn't declare that type (it declares %s)", u.stream.Name, ev.Type, strings.Join(u.stream.Events.Types(), ", "))
	}
	return false
}

func wallSince(t time.Time) time.Duration { return time.Now().Round(0).Sub(t.Round(0)) }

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

func (r *Runner) handle(stream Stream, reading Read) {
	reading.At = time.Now()
	if failed := reading.Failed.String(); failed != "" {
		if was := r.StreamLog(stream.Name).Failing(); was == nil || was.Error != failed {
			r.Log("stream %s: %s", stream.Name, failed)
		}
	}
	if fresh := r.Change(stream.Name, reading); len(fresh) > 0 {
		r.Heard(stream.Name, fresh)
	}
}
