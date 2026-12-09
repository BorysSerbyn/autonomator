package watchers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const (
	pollCheck        = 5 * time.Second
	streamUp         = time.Minute
	MaxStreamBackoff = 5 * time.Minute
)

type Runner struct {
	StatePath                     string
	Awake                         func() bool
	Slept                         func(since time.Time) bool
	Settle, AwakePoll, MinBackoff time.Duration
	Log                           func(format string, args ...any)
	Heard                         func(ctx context.Context, watcher string, evs []occurrence.Observed, now time.Time)

	mu      sync.Mutex
	state   *State
	running map[string]*running
	runs    sync.WaitGroup
}

type Run struct {
	Watcher Watcher
	Key     string
	Invoke  func() (programs.Invocation, error)
}

type running struct {
	cancel context.CancelFunc
	key    string
}

func (r *Runner) Load() {
	st, err := LoadState(r.StatePath)
	if err != nil {
		r.Log("watcher state: %v (starting afresh: events may be acted on again)", err)
		st, _ = LoadState("")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state = st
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
	for _, w := range want {
		keep[w.Watcher.Name+"\x00"+w.Key] = true
	}
	for name, run := range r.running {
		if !keep[name+"\x00"+run.key] {
			r.Log("watcher %s: stopping", name)
			run.cancel()
			delete(r.running, name)
		}
	}
	for _, w := range want {
		if _, ok := r.running[w.Watcher.Name]; ok {
			continue
		}
		wctx, cancel := context.WithCancel(ctx)
		r.running[w.Watcher.Name] = &running{cancel: cancel, key: w.Key}
		r.Log("watcher %s: starting (%s)", w.Watcher.Name, w.Watcher.Mode)
		r.runs.Add(1)
		go func() {
			defer r.runs.Done()
			if w.Watcher.Mode == ModeStream {
				r.stream(wctx, w)
			} else {
				r.poll(wctx, w)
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
	w := run.Watcher
	r.mu.Lock()
	var last time.Time
	if ws := r.state.Watchers[w.Name]; ws != nil && ws.LastPollAt != nil {
		last = *ws.LastPollAt
	}
	r.mu.Unlock()
	for {
		checked := time.Now()
		for !last.IsZero() && wallSince(last) < w.Interval {
			if !sleepCtx(ctx, min(w.Interval-wallSince(last), pollCheck)) {
				return
			}
			if r.Slept(checked) {
				r.Log("watcher %s: the computer woke up; polling once the network is back", w.Name)
				if !sleepCtx(ctx, r.Settle) {
					return
				}
			}
			checked = time.Now()
		}
		if !r.awake(ctx) {
			return
		}
		inv, err := run.Invoke()
		var evs []occurrence.Observed
		cursor := r.cursor(w.Name)
		if err == nil {
			evs, cursor, err = Poll(ctx, w, inv, cursor)
		}
		last = time.Now()
		if ctx.Err() != nil {
			return
		}
		r.handle(ctx, w.Name, evs, &cursor, err)
	}
}

func (r *Runner) stream(ctx context.Context, run Run) {
	w := run.Watcher
	backoff := r.MinBackoff
	for {
		if !r.awake(ctx) {
			return
		}
		inv, err := run.Invoke()
		started := time.Now()
		if err == nil {
			r.mu.Lock()
			r.state.Of(w.Name).StartedAt = &started
			r.mu.Unlock()
			err = Stream(ctx, w, inv, r.cursor(w.Name),
				func(ev occurrence.Observed) { r.handle(ctx, w.Name, []occurrence.Observed{ev}, nil, nil) },
				func(c string) { r.update(w.Name, func(ws *WatcherState) { ws.Cursor = c }) })
			if err == nil {
				err = errors.New("it ended")
			}
			err = fmt.Errorf("its stream ended: %w", err)
		}
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) >= streamUp {
			backoff = r.MinBackoff
			r.Log("watcher %s: %v; starting it again", w.Name, err)
			r.update(w.Name, (*WatcherState).Worked)
		} else {
			r.handle(ctx, w.Name, nil, nil, err)
		}
		if !sleepCtx(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, MaxStreamBackoff)
	}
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

func (r *Runner) cursor(watcher string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ws := r.state.Watchers[watcher]; ws != nil {
		return ws.Cursor
	}
	return ""
}

func (r *Runner) update(watcher string, change func(*WatcherState)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change(r.state.Of(watcher))
	r.save()
}

func (r *Runner) save() {
	if err := r.state.Save(r.StatePath); err != nil {
		r.Log("watcher state: %v", err)
	}
}

func (r *Runner) handle(ctx context.Context, watcher string, evs []occurrence.Observed, cursor *string, err error) {
	now := time.Now()
	r.mu.Lock()
	r.ready()
	ws := r.state.Of(watcher)
	if err != nil {
		if ws.Error != err.Error() {
			r.Log("watcher %s: %v", watcher, err)
		}
		ws.Failed(err, now)
		r.save()
		r.mu.Unlock()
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
	r.mu.Unlock()
	if len(fresh) > 0 {
		r.Heard(ctx, watcher, fresh, now)
	}
}

func (r *Runner) ClearErrors(names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ready()
	cleared := false
	for _, name := range names {
		if ws := r.state.Watchers[name]; ws != nil && ws.Error != "" {
			ws.Worked()
			cleared = true
		}
	}
	if cleared {
		r.save()
	}
}
