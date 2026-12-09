package dispatch

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const MaxPending = 50

type Due struct {
	Target     string
	Occurrence occurrence.Occurrence
	Staleness  time.Duration
	Parallel   bool
	Merge      func(waiting, next occurrence.Occurrence) occurrence.Occurrence
	QueuedAt   *time.Time
}

type Dispatcher struct {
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
	var missed, queued []*Due
	d.mu.Lock()
	for i := range dues {
		due := &dues[i]
		t := d.target(due.Target)
		switch {
		case due.Merge != nil && t.queued != nil:
			t.queued.Occurrence = due.Merge(t.queued.Occurrence, due.Occurrence)
		case due.Merge != nil && len(t.pending) > 0:
			last := t.pending[len(t.pending)-1]
			last.Occurrence = due.Merge(last.Occurrence, due.Occurrence)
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
		d.Missed(*m, d.now().Sub(m.Occurrence.At))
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
			d.finished(ctx, due.Target, false)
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
	if late, stale := occurrence.Stale(due.Occurrence.At, now, due.Staleness); stale {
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
		sort.SliceStable(d.queue, func(a, b int) bool {
			if d.queue[a].Staleness != d.queue[b].Staleness {
				return d.queue[a].Staleness < d.queue[b].Staleness
			}
			return d.queue[a].Target < d.queue[b].Target
		})
		due := d.queue[0]
		d.queue = d.queue[1:]
		d.target(due.Target).queued = nil
		now := d.now()
		d.mu.Unlock()
		d.runOne(ctx, due, now)
		d.finished(ctx, due.Target, true)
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

func (d *Dispatcher) Drop(name string) (Due, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[name]
	if t == nil {
		return Due{}, false
	}
	t.pending = nil
	if t.queued == nil {
		return Due{}, false
	}
	due := *t.queued
	for i, q := range d.queue {
		if q == t.queued {
			d.queue = append(d.queue[:i], d.queue[i+1:]...)
			break
		}
	}
	t.queued, t.busy = nil, false
	return due, true
}

func (d *Dispatcher) Wait() { d.runs.Wait() }
