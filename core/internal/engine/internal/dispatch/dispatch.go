package dispatch

import (
	"context"
	"math"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const MaxPending = 50

const NeverStale time.Duration = math.MaxInt64

type Due struct {
	Occurrence occurrence.Actual
	Staleness  time.Duration
	Parallel   bool
	Batch      bool
	Newest     bool
	QueuedAt   *time.Time
	Asked      any
	submitted  time.Time
}

func (d Due) Hook() string { return d.Occurrence.Hook() }

func (d *Due) hold(occ occurrence.Actual) {
	if d.Newest {
		occ = occ.Newest()
	}
	d.Occurrence = occ
}

func (d Due) staleAt() time.Time {
	at := d.Occurrence.Earliest()
	if !d.submitted.IsZero() && d.submitted.Before(at) {
		at = d.submitted
	}
	return at.Add(d.Staleness)
}

func first(a, b *Due) bool {
	if sa, sb := a.staleAt(), b.staleAt(); !sa.Equal(sb) {
		return sa.Before(sb)
	}
	return a.Hook() < b.Hook()
}

type Dispatcher struct {
	Ctx    context.Context
	Run    func(ctx context.Context, d Due)
	Missed func(d Due, late time.Duration)
	Queued func(d Due)
	Now    func() time.Time

	mu      sync.Mutex
	targets map[string]*target
	queue   []*Due
	working bool
	runs    sync.WaitGroup
}

type target struct {
	busy    bool
	queued  *Due
	pending []*Due
}

func (d *Dispatcher) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Dispatcher) target(name string) *target {
	if d.targets == nil {
		d.targets = map[string]*target{}
	}
	t := d.targets[name]
	if t == nil {
		t = &target{}
		d.targets[name] = t
	}
	return t
}

func (d *Dispatcher) Submit(ctx context.Context, due Due) { d.SubmitAll(ctx, []Due{due}) }

func (d *Dispatcher) SubmitAll(ctx context.Context, dues []Due) {
	if d.Ctx != nil {
		ctx = d.Ctx
	}
	var missed, queued []*Due
	order := make([]*Due, len(dues))
	now := d.now()
	for i := range dues {
		dues[i].hold(dues[i].Occurrence)
		dues[i].submitted = now
		order[i] = &dues[i]
	}
	sort.SliceStable(order, func(a, b int) bool { return first(order[a], order[b]) })
	d.mu.Lock()
	for _, due := range order {
		t := d.target(due.Hook())
		switch {
		case due.Batch && t.queued != nil:
			t.queued.hold(t.queued.Occurrence.With(due.Occurrence))
		case due.Batch && len(t.pending) > 0:
			last := t.pending[len(t.pending)-1]
			last.hold(last.Occurrence.With(due.Occurrence))
		case t.busy && len(t.pending) >= MaxPending:
			missed = append(missed, due)
		case t.busy:
			t.pending = append(t.pending, due)
		default:
			queued = append(queued, d.start(ctx, t, due, false)...)
		}
	}
	d.mu.Unlock()
	for _, m := range missed {
		d.Missed(*m, d.now().Sub(m.Occurrence.At()))
	}
	d.announce(queued)
}

func (d *Dispatcher) start(ctx context.Context, t *target, due *Due, ownTurn bool) []*Due {
	t.busy = true
	if due.Parallel {
		now := d.now()
		d.runs.Add(1)
		go func() {
			defer d.runs.Done()
			d.runOne(ctx, due, now)
			d.finished(ctx, due.Hook(), false)
		}()
		return nil
	}
	var waiting []*Due
	if d.working && !ownTurn || len(d.queue) > 0 {
		at := d.now()
		due.QueuedAt = &at
		waiting = append(waiting, due)
	}
	t.queued = due
	d.queue = append(d.queue, due)
	if !d.working {
		d.working = true
		d.runs.Add(1)
		go d.work(ctx)
	}
	return waiting
}

func (d *Dispatcher) announce(waiting []*Due) {
	if d.Queued == nil {
		return
	}
	for _, w := range waiting {
		d.Queued(*w)
	}
}

func (d *Dispatcher) runOne(ctx context.Context, due *Due, now time.Time) {
	if late, stale := due.Occurrence.Stale(now, due.Staleness); stale {
		d.Missed(*due, late)
		return
	}
	d.Run(ctx, *due)
}

func (d *Dispatcher) work(ctx context.Context) {
	defer d.runs.Done()
	for {
		d.mu.Lock()
		if len(d.queue) == 0 {
			d.working = false
			d.mu.Unlock()
			return
		}
		sort.SliceStable(d.queue, func(a, b int) bool { return first(d.queue[a], d.queue[b]) })
		due := d.queue[0]
		d.queue = d.queue[1:]
		d.target(due.Hook()).queued = nil
		now := d.now()
		d.mu.Unlock()
		d.runOne(ctx, due, now)
		d.finished(ctx, due.Hook(), true)
	}
}

func (d *Dispatcher) finished(ctx context.Context, name string, byWorker bool) {
	d.mu.Lock()
	t := d.target(name)
	t.busy = false
	var queued []*Due
	if len(t.pending) > 0 {
		next := t.pending[0]
		t.pending = t.pending[1:]
		queued = d.start(ctx, t, next, byWorker)
	}
	d.mu.Unlock()
	d.announce(queued)
}

func (d *Dispatcher) Busy(name string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[name]
	return t != nil && t.busy
}

func (d *Dispatcher) Drop(name string) []Due {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[name]
	if t == nil {
		return nil
	}
	var dropped []Due
	for _, p := range t.pending {
		dropped = append(dropped, *p)
	}
	t.pending = nil
	if t.queued == nil {
		return dropped
	}
	d.queue = slices.DeleteFunc(d.queue, func(q *Due) bool { return q == t.queued })
	dropped = append([]Due{*t.queued}, dropped...)
	t.queued, t.busy = nil, false
	return dropped
}

func (d *Dispatcher) Wait() { d.runs.Wait() }
