package streams

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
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
	StatePath                     string
	Awake                         func() bool
	Slept                         func(since time.Time) bool
	Settle, AwakePoll, MinBackoff time.Duration
	Log                           func(format string, args ...any)
	Heard                         func(ctx context.Context, stream string, evs []occurrence.Observed, now time.Time)
	FailuresChanged               func()

	mu      sync.Mutex
	state   *State
	refused error
	unsaved string
	running map[string]*running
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

func (r *Runner) Load(setAside func(why error) error) {
	st, err := LoadState(r.StatePath)
	var refused error
	if err != nil {
		refused = setAside(err)
		st, _ = LoadState("")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state, r.refused = st, refused
}

func (r *Runner) Unsaved() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.unsaved
}

func (r *Runner) ready() {
	if r.state == nil {
		r.state, _ = LoadState("")
	}
	if r.running == nil {
		r.running = map[string]*running{}
	}
}

func (r *Runner) Sync(ctx context.Context, want []Run) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ready()
	keep := map[string]bool{}
	for _, wanted := range want {
		keep[wanted.Stream.Name+"\x00"+wanted.Key] = true
	}
	for name, run := range r.running {
		if !keep[name+"\x00"+run.key] {
			r.Log("stream %s: stopping", name)
			run.cancel()
			delete(r.running, name)
		}
	}
	for _, wanted := range want {
		if _, ok := r.running[wanted.Stream.Name]; ok {
			continue
		}
		wctx, cancel := context.WithCancel(ctx)
		r.running[wanted.Stream.Name] = &running{cancel: cancel, key: wanted.Key}
		r.Log("stream %s: starting (%s)", wanted.Stream.Name, wanted.Stream.Mode)
		r.runs.Add(1)
		go func() {
			defer r.runs.Done()
			if wanted.Stream.Mode == ModeLive {
				r.live(wctx, wanted)
			} else {
				r.poll(wctx, wanted)
			}
		}()
	}
}

func (r *Runner) Stop() {
	r.mu.Lock()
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
	r.mu.Lock()
	var last time.Time
	if ws := r.state.Streams[stream.Name]; ws != nil && ws.LastPollAt != nil {
		last = *ws.LastPollAt
	}
	r.mu.Unlock()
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
		evs, cursor, err := r.readPoll(ctx, stream, r.cursor(stream.Name))
		last = time.Now()
		if ctx.Err() != nil {
			return
		}
		r.handle(ctx, stream.Name, evs, &cursor, err)
	}
}

func (r *Runner) live(ctx context.Context, run Run) {
	stream := run.Stream
	backoff := r.MinBackoff
	for {
		if !r.awake(ctx) {
			return
		}
		started := time.Now()
		r.mu.Lock()
		r.state.Of(stream.Name).StartedAt = &started
		r.mu.Unlock()
		err := r.readLive(ctx, stream, r.cursor(stream.Name),
			func(ev occurrence.Observed) { r.handle(ctx, stream.Name, []occurrence.Observed{ev}, nil, nil) },
			func(c string) { r.update(stream.Name, func(ws *StreamState) { ws.Cursor = c }) },
			func(err error) { r.handle(ctx, stream.Name, nil, nil, err) })
		if err == nil {
			err = errors.New("it ended")
		}
		err = fmt.Errorf("it stopped: %w", err)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) >= liveUp {
			backoff = r.MinBackoff
			r.Log("stream %s: %v; starting it again", stream.Name, err)
			r.update(stream.Name, (*StreamState).Worked)
		} else {
			r.handle(ctx, stream.Name, nil, nil, err)
		}
		if !sleepCtx(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, MaxLiveBackoff)
	}
}

func (r *Runner) readPoll(ctx context.Context, stream Stream, cursor string) ([]occurrence.Observed, string, error) {
	ctx, cancel := context.WithTimeout(ctx, stream.Timeout)
	defer cancel()
	out := &limited{max: MaxPollOutput}
	err := r.read(ctx, stream, cursor, out)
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

func (r *Runner) readLive(ctx context.Context, stream Stream, cursor string, event func(occurrence.Observed), setCursor func(string), skipped func(error)) error {
	undeclared := r.undeclared(stream)
	lw := &lineWriter{fn: func(raw []byte) {
		ev, c, err := ParseLine(raw, time.Now())
		switch {
		case err != nil:
			skipped(fmt.Errorf("skipped a line it printed: %w", err))
		case c != nil:
			setCursor(*c)
		case ev != nil && undeclared.keep(*ev):
			ev.Stream = stream.Name
			event(*ev)
		}
	}, skipped: skipped, max: stream.lineCap()}
	err := r.read(ctx, stream, cursor, lw)
	lw.flush()
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func (r *Runner) read(ctx context.Context, stream Stream, cursor string, w io.Writer) (err error) {
	defer func() {
		if p := recover(); p != nil {
			r.Log("stream %s: panicked: %v\n%s", stream.Name, p, debug.Stack())
			err = fmt.Errorf("it panicked: %v", p)
		}
	}()
	return stream.Lines(ctx, cursor, w)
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
	if u.stream.prints(ev.Type) {
		return true
	}
	if !u.logged[ev.Type] {
		u.logged[ev.Type] = true
		u.log("stream %s: dropped its %s events: it doesn't declare that type (it declares %s)", u.stream.Name, ev.Type, strings.Join(u.stream.Types, ", "))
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

func (r *Runner) States() map[string]*StreamState {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ready()
	out := make(map[string]*StreamState, len(r.state.Streams))
	for name, st := range r.state.Streams {
		c := *st
		c.Seen = nil
		out[name] = &c
	}
	return out
}

func (r *Runner) cursor(stream string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ws := r.state.Streams[stream]; ws != nil {
		return ws.Cursor
	}
	return ""
}

func (r *Runner) update(stream string, change func(*StreamState)) {
	r.mu.Lock()
	ws := r.state.Of(stream)
	was := ws.Failing().String()
	change(ws)
	r.save()
	failing := ws.Failing().String()
	r.mu.Unlock()
	r.failingChanged(was, failing)
}

func (r *Runner) failingChanged(was, now string) {
	if was != now && r.FailuresChanged != nil {
		r.FailuresChanged()
	}
}

func (r *Runner) save() {
	err := r.refused
	if err == nil {
		err = r.state.Save(r.StatePath)
	}
	was := r.unsaved
	r.unsaved = ""
	if err != nil {
		r.unsaved = err.Error()
	}
	if r.unsaved != was {
		r.Log("stream state: %s", cmp.Or(r.unsaved, "saved again"))
		if r.FailuresChanged != nil {
			go r.FailuresChanged()
		}
	}
}

func (r *Runner) handle(ctx context.Context, stream string, evs []occurrence.Observed, cursor *string, err error) {
	now := time.Now()
	r.mu.Lock()
	r.ready()
	ws := r.state.Of(stream)
	was := ws.Failing().String()
	if err != nil {
		if was != said.TextOf(err).String() {
			r.Log("stream %s: %v", stream, err)
		}
		ws.Failed(err, now)
		r.save()
		failing := ws.Failing().String()
		r.mu.Unlock()
		r.failingChanged(was, failing)
		return
	}
	if cursor != nil {
		at := now
		ws.LastPollAt, ws.Cursor = &at, *cursor
		ws.Worked()
	}
	fresh := ws.New(evs, now)
	if len(fresh) > 0 && cursor == nil {
		ws.Worked()
	}
	r.save()
	failing := ws.Failing().String()
	r.mu.Unlock()
	r.failingChanged(was, failing)
	if len(fresh) > 0 {
		r.Heard(ctx, stream, fresh, now)
	}
}

func (r *Runner) Dismiss(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ready()
	ws := r.state.Streams[name]
	if ws == nil || ws.Failing().IsZero() {
		return false
	}
	ws.Worked()
	r.save()
	return true
}
