package watchers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

// Runner timings.
const (
	// pollCheck is how often a poll watcher waiting for its interval checks
	// the clock (a sleep shows up as its interval having passed).
	pollCheck = 5 * time.Second
	// streamUp is how long a stream must run to count as working: one that
	// ends sooner is failing, and is started again after a longer pause.
	streamUp = time.Minute
	// MaxStreamBackoff is the longest pause before a stream is started again.
	MaxStreamBackoff = 5 * time.Minute
)

// Runner runs the daemon's watchers and keeps their state (StatePath): each
// one's cursor and the events it has seen, so an event is acted on at most
// once, across restarts, and how it last went.
//
//   - A watcher isn't polled, nor a stream started, until the computer is
//     fully awake (Awake); once it is, a poll watcher due while asleep is
//     polled at once, after Settle for the network to come back.
//   - A poll watcher runs every interval by the wall clock. A stream is
//     started again when it ends: at once after one that kept running, after
//     a pause that doubles from MinBackoff (up to MaxStreamBackoff) after one
//     that keeps ending.
//   - What a watcher prints that it hasn't before is saved as seen, with its
//     cursor, before it's handed to Heard.
type Runner struct {
	StatePath string
	// Awake reports whether the computer is fully awake (not a maintenance
	// wake); Slept whether it slept since a time.
	Awake func() bool
	Slept func(since time.Time) bool
	// Settle is how long the network gets after a wake; AwakePoll how often
	// one waiting for a full wake checks; MinBackoff the first pause before
	// a stream is started again.
	Settle, AwakePoll, MinBackoff time.Duration
	Log                           func(format string, args ...any)
	// Heard is given the new events a watcher printed, once they're saved.
	Heard func(ctx context.Context, watcher string, evs []Event, now time.Time)

	mu      sync.Mutex
	state   *State
	running map[string]*running
	runs    sync.WaitGroup
}

// Run is a watcher the Runner is to keep running. Key is what it runs (it's
// started again when that changes); Invoke how it's run, called right before
// each start.
type Run struct {
	Watcher Watcher
	Key     string
	Invoke  func() (programs.Invocation, error)
}

type running struct {
	cancel context.CancelFunc
	key    string
}

// Load reads its state; one that can't be read starts afresh (events may be
// acted on again), and says so.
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

// ready makes sure it has a state and a map of what runs (locked): one
// used before Load starts afresh.
func (r *Runner) ready() {
	if r.state == nil {
		r.state, _ = LoadState("")
	}
	if r.running == nil {
		r.running = map[string]*running{}
	}
}

// Sync runs the watchers in want and stops the others.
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

// Stop stops every watcher and waits for them.
func (r *Runner) Stop() {
	r.mu.Lock()
	for name, run := range r.running {
		run.cancel()
		delete(r.running, name)
	}
	r.mu.Unlock()
	r.runs.Wait()
}

// awake waits until the computer is fully awake (false: ctx ended first).
func (r *Runner) awake(ctx context.Context) bool {
	for !r.Awake() {
		if !sleepCtx(ctx, r.AwakePoll) {
			return false
		}
	}
	return true
}

// poll polls a watcher every interval, by the wall clock: a poll due while
// the computer slept runs once it's fully awake again (after the network
// has had Settle to come back), never in a maintenance wake.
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
		var evs []Event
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

// stream runs a stream watcher, starting it again when it ends.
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
				func(ev Event) { r.handle(ctx, w.Name, []Event{ev}, nil, nil) },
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
			backoff = r.MinBackoff // it was working: start it again now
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

// wallSince is how long ago t was by the wall clock, which goes on while
// the computer sleeps (Go's monotonic clock doesn't, on macOS and Linux).
func wallSince(t time.Time) time.Duration { return time.Now().Round(0).Sub(t.Round(0)) }

// sleepCtx waits for d, or until ctx ends (false).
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

// update changes a watcher's state and saves it.
func (r *Runner) update(watcher string, change func(*WatcherState)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change(r.state.Of(watcher))
	r.save()
}

// save writes the state (locked).
func (r *Runner) save() {
	if err := r.state.Save(r.StatePath); err != nil {
		r.Log("watcher state: %v", err)
	}
}

// handle takes what a watcher printed: a poll's events and cursor, or one
// event from a stream (cursor nil), or (err) why it failed. The events it
// hasn't printed before are saved as seen, with its cursor, then handed to
// Heard.
func (r *Runner) handle(ctx context.Context, watcher string, evs []Event, cursor *string, err error) {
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
	if cursor != nil { // a poll that worked
		at := now
		ws.LastPollAt, ws.Cursor = &at, *cursor
		ws.Worked()
	}
	fresh := ws.New(evs, now)
	if len(fresh) > 0 && cursor == nil {
		ws.Worked() // a stream printing events works
	}
	// Saved before they're acted on: an event is acted on at most once.
	r.save()
	r.mu.Unlock()
	if len(fresh) > 0 {
		r.Heard(ctx, watcher, fresh, now)
	}
}

// ClearErrors clears the last error of the watchers among names (their
// permissions changed): how it went before no longer says how it goes,
// until it works or fails again.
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
