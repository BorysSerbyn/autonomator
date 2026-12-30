package dispatch

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/going"
)

const MaxPending = 50

type Dispatcher struct {
	Going *going.Count

	mu      sync.Mutex
	ctx     context.Context
	targets map[string]*target
	queue   []*Job
	working bool
}

type target struct {
	of      string
	halt    context.CancelCauseFunc
	idle    chan struct{}
	queued  *Job
	pending []*Job
}

func (d *Dispatcher) RunsUnder(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = ctx
}

func (d *Dispatcher) Take(ctx context.Context, j Job) error {
	if j.atOnce {
		return j.does(ctx, j)
	}
	j.at = time.Now()
	d.mu.Lock()
	waits, full := d.place(&j)
	d.mu.Unlock()
	switch {
	case full:
		j.Admits.Full(j)
	case waits != nil:
		waits.Admits.Queued(*waits)
	}
	return nil
}

func (t *target) waits() []*Job {
	if t.queued == nil {
		return slices.Clone(t.pending)
	}
	return append([]*Job{t.queued}, t.pending...)
}

func (d *Dispatcher) place(j *Job) (queued *Job, full bool) {
	t := d.targets[j.Of()]
	if t == nil {
		if d.targets == nil {
			d.targets = map[string]*target{}
		}
		t = &target{of: j.Of()}
		d.targets[j.Of()] = t
		return d.start(t, j, false), false
	}
	for _, waits := range slices.Backward(t.waits()) {
		if waits.Way.OnlyLatest && j.Way.OnlyLatest {
			waits.Why, waits.Way, waits.Admits, waits.does = j.Why, j.Way, j.Admits, j.does
			return nil, false
		}
	}
	at := len(t.pending)
	if last := at - 1; last >= 0 && t.pending[last].Why.CatchesUp() {
		at = last
	}
	if at >= MaxPending && !j.Way.OnlyLatest {
		return nil, true
	}
	t.pending = slices.Insert(t.pending, at, j)
	return nil, false
}

func (d *Dispatcher) start(t *target, j *Job, ownTurn bool) (waiting *Job) {
	if !j.Way.OneAtATime {
		d.Going.Go(func() {
			d.run(t, j)
			d.finished(t, false)
		})
		return nil
	}
	if d.working && !ownTurn || len(d.queue) > 0 {
		j.QueuedAt = cmp.Or(j.QueuedAt, new(time.Now()))
		waiting = new(*j)
	}
	t.queued = j
	d.queue = append(d.queue, j)
	if !d.working {
		d.working = true
		d.Going.Go(d.work)
	}
	return waiting
}

func (d *Dispatcher) run(t *target, j *Job) {
	d.mu.Lock()
	ctx, halt := context.WithCancelCause(cmp.Or(d.ctx, context.Background()))
	defer halt(nil)
	t.halt = halt
	d.mu.Unlock()
	var admitted bool
	if j.Why, admitted = j.Admits.Admits(ctx, *j); admitted {
		_ = j.does(ctx, *j)
	}
}

func (d *Dispatcher) work() {
	for {
		d.mu.Lock()
		if len(d.queue) == 0 {
			d.working = false
			d.mu.Unlock()
			return
		}
		sort.SliceStable(d.queue, func(a, b int) bool { return first(d.queue[a], d.queue[b]) })
		j := d.queue[0]
		d.queue = slices.Delete(d.queue, 0, 1)
		t := d.targets[j.Of()]
		t.queued = nil
		d.mu.Unlock()
		d.run(t, j)
		d.finished(t, true)
	}
}

func (d *Dispatcher) finished(t *target, byWorker bool) {
	d.mu.Lock()
	t.halt = nil
	if t.idle != nil {
		close(t.idle)
		t.idle = nil
	}
	var waits *Job
	if len(t.pending) > 0 {
		next := t.pending[0]
		t.pending = slices.Delete(t.pending, 0, 1)
		waits = d.start(t, next, byWorker)
	} else {
		delete(d.targets, t.of)
	}
	d.mu.Unlock()
	if waits != nil {
		waits.Admits.Queued(*waits)
	}
}

func (d *Dispatcher) StillQueued(j Job) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[j.Of()]
	return t != nil && t.queued != nil && t.queued.QueuedAt == j.QueuedAt
}

func (d *Dispatcher) Busy(of string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.targets[of] != nil
}

func (d *Dispatcher) Drop(of string) (dropped []Job) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[of]
	if t == nil {
		return nil
	}
	for _, j := range t.waits() {
		dropped = append(dropped, *j)
	}
	t.pending = nil
	if t.queued != nil {
		d.queue = slices.DeleteFunc(d.queue, func(q *Job) bool { return q == t.queued })
		delete(d.targets, of)
	}
	return dropped
}

func (d *Dispatcher) Stop(ctx context.Context, of string, cause error) bool {
	d.mu.Lock()
	t := d.targets[of]
	if t == nil || t.halt == nil {
		d.mu.Unlock()
		return false
	}
	t.halt(cause)
	if t.idle == nil {
		t.idle = make(chan struct{})
	}
	idle := t.idle
	d.mu.Unlock()
	select {
	case <-idle:
	case <-ctx.Done():
	}
	return true
}
