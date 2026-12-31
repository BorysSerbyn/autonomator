package dispatch

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sort"
	"sync"
	"time"
)

const MaxPending = 50

var (
	ErrDropped = errors.New("dropped before it ran")
	errFull    = errors.New("too many wait already")
	ErrStuck   = errors.New("it's stuck")
	errGone    = errors.New("its hook isn't there any more")
)

type Dispatcher struct {
	Hook       func(name string) *Hook
	Gone       func(j Job)
	StuckOrNot func(hook string)

	WaitsAtMost time.Duration

	mu      sync.Mutex
	ctx     context.Context
	targets map[string]*target
	queue   []*Job
	working bool
	closing bool
	going   map[position]int
	held    map[place]map[*Job]bool
	limit   *time.Timer
	limitAt time.Time
	round   int
	built   chan struct{}
	runs    sync.WaitGroup
}

type target struct {
	running   *Job
	busy      bool
	late      bool
	stuck     bool
	countdown *time.Timer
	halt      context.CancelCauseFunc
	idle      chan struct{}
	queued    *Job
	pending   []*Job
	held      *Job
	later     chan struct{}
}

func (t *target) noLater() {
	if t.later != nil {
		close(t.later)
		t.later = nil
	}
}

func (t *target) isAtIt(j *Job) bool {
	switch {
	case t.later != nil:
		j.ended(nil)
	case t.busy && len(t.waits()) == 0:
		t.running.awaited = append(t.running.awaited, j.awaited...)
	default:
		return false
	}
	return true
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

func (d *Dispatcher) forgetsIfDone(hook string) {
	if t := d.targets[hook]; t != nil && !t.busy && t.held == nil && t.later == nil {
		delete(d.targets, hook)
	}
}

func (d *Dispatcher) RunsUnder(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = ctx
}

func (d *Dispatcher) runsUnder() context.Context { return cmp.Or(d.ctx, context.Background()) }

func (d *Dispatcher) Take(jobs ...Job) {
	var gone, full []*Job
	var queued []Job
	order, once := make([]*Job, 0, len(jobs)), map[string]*Job{}
	now := time.Now()
	for i := range jobs {
		j := &jobs[i]
		j.At, j.again = now, new(time.Duration)
		if j.hook = d.Hook(j.Hook()); j.hook == nil {
			gone = append(gone, j)
			continue
		}
		j.way = j.hook.way(j.Why)
		if j.Why.Empty() {
			if same := once[j.Hook()]; same != nil {
				same.absorb(j)
				continue
			}
			once[j.Hook()] = j
		}
		order = append(order, j)
	}
	sort.SliceStable(order, func(a, b int) bool {
		if x, y := order[a].way.position(), order[b].way.position(); x != y {
			return x.before(y)
		}
		return first(order[a], order[b])
	})
	d.mu.Lock()
	for _, j := range order {
		t := d.target(j.Hook())
		t.letsGoOf(j)
		if j.way.OnlyIdle && t.busy || d.closed() {
			j.ended(ErrDropped)
			d.forgetsIfDone(j.Hook())
			continue
		}
		if j.InItsPace && t.isAtIt(j) {
			continue
		}
		t.noLater()
		if t.busy && !t.running.way.Unawaited {
			t.running.followedBy(j)
		}
		if !t.busy && d.hasToWait(j) {
			d.hold(j)
			continue
		}
		waits, isFull := d.place(j)
		queued = append(queued, waits...)
		if isFull {
			full = append(full, j)
		}
	}
	d.mu.Unlock()
	for _, j := range gone {
		d.gone(*j)
		j.ended(errGone)
	}
	for _, j := range full {
		j.hook.admission.Full(*j)
		j.ended(errFull)
	}
	announce(queued)
}

func (d *Dispatcher) gone(j Job) {
	if d.Gone != nil {
		d.Gone(j)
	}
}

func (t *target) waits() []*Job {
	if t.queued == nil {
		return slices.Clone(t.pending)
	}
	return append([]*Job{t.queued}, t.pending...)
}

func (d *Dispatcher) place(j *Job) (queued []Job, full bool) {
	t := d.target(j.Hook())
	if !t.busy {
		return d.start(t, j, false), false
	}
	for _, waits := range slices.Backward(t.waits()) {
		if waits.way.Merges && j.way.Merges {
			waits.absorb(j)
			return nil, false
		}
	}
	at := len(t.pending)
	if last := at - 1; last >= 0 && t.pending[last].Why.CatchesUp() {
		at = last
	}
	if at >= MaxPending && !j.way.Merges {
		return nil, true
	}
	t.pending = slices.Insert(t.pending, at, j)
	return nil, false
}

func (d *Dispatcher) start(t *target, j *Job, ownTurn bool) []Job {
	t.began(d, j)
	if !j.way.OneAtATime {
		d.runs.Go(func() { d.finished(j, d.runOne(j), false) })
		return nil
	}
	var waiting []Job
	if d.working && !ownTurn || len(d.queue) > 0 {
		if j.QueuedAt == nil {
			j.QueuedAt = new(time.Now())
		}
		waiting = append(waiting, *j)
	}
	t.queued = j
	d.queue = append(d.queue, j)
	if !d.working {
		d.working = true
		d.runs.Add(1)
		go d.work()
	}
	return waiting
}

func announce(waiting []Job) {
	for _, w := range waiting {
		w.hook.admission.Queued(w)
	}
}

func (d *Dispatcher) StillQueued(j Job) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[j.Hook()]
	return t != nil && t.queued != nil && t.queued.QueuedAt == j.QueuedAt
}

func (d *Dispatcher) runOne(j *Job) error {
	d.mu.Lock()
	taken := *j
	ctx, halt := context.WithCancelCause(setOffBy(d.runsUnder(), j))
	defer halt(nil)
	d.target(j.Hook()).halt = halt
	d.mu.Unlock()
	if taken.way.Turn != Building {
		_ = d.OnceBuilt(ctx)
	}
	h := d.Hook(taken.Hook())
	if h == nil {
		d.gone(taken)
		return errGone
	}
	var admitted bool
	if taken.Why, admitted = h.admission.Admits(ctx, taken); !admitted {
		return nil
	}
	d.getsStuckAfter(taken.way.AtMost, h.name, j)
	return h.run(ctx, taken)
}

func (d *Dispatcher) work() {
	defer d.runs.Done()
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
		d.target(j.Hook()).queued = nil
		d.mu.Unlock()
		d.finished(j, d.runOne(j), true)
	}
}

func (d *Dispatcher) finished(j *Job, err error, byWorker bool) {
	d.mu.Lock()
	hook := j.Hook()
	t := d.target(hook)
	wasStuck := t.stuck
	t.ended(d)
	j.ended(err)
	t.halt = nil
	if t.idle != nil {
		close(t.idle)
		t.idle = nil
	}
	var queued []Job
	switch {
	case len(t.pending) > 0 && d.hasToWait(t.pending[0]):
		for _, j := range t.pending {
			d.hold(j)
		}
		t.pending = nil
	case len(t.pending) > 0:
		next := t.pending[0]
		t.pending = slices.Delete(t.pending, 0, 1)
		queued = d.start(t, next, byWorker)
	case *j.again > 0 && !d.closing:
		d.later(t, *j, *j.again)
	}
	d.letGoWhatCan()
	d.saysWhenBuilt()
	d.forgetsIfDone(hook)
	d.mu.Unlock()
	announce(queued)
	if wasStuck {
		d.stuckOrNot(hook)
	}
}

func (d *Dispatcher) later(t *target, j Job, after time.Duration) {
	j.awaited = nil
	cancelled, over := make(chan struct{}), d.runsUnder().Done()
	t.later = cancelled
	d.runs.Add(1)
	go func() {
		defer d.runs.Done()
		select {
		case <-time.After(after):
			d.mu.Lock()
			still := t.later == cancelled
			if still {
				t.later = nil
				d.forgetsIfDone(j.Hook())
			}
			d.mu.Unlock()
			if still {
				d.Take(j)
			}
		case <-cancelled:
		case <-over:
		}
	}()
}

func (d *Dispatcher) Busy(name string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[name]
	return t != nil && t.busy
}

func (d *Dispatcher) Drop(name string) (dropped []Job) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[name]
	if t == nil {
		return nil
	}
	t.noLater()
	drop := func(j *Job) {
		j.ended(ErrDropped)
		dropped = append(dropped, *j)
	}
	for _, j := range t.waits() {
		drop(j)
	}
	if t.queued != nil {
		d.queue = slices.DeleteFunc(d.queue, func(q *Job) bool { return q == t.queued })
		t.ended(d)
	}
	t.queued, t.pending = nil, nil
	if h := d.letsGo(t); h != nil {
		drop(h)
	}
	d.forgetsIfDone(name)
	return dropped
}

func (d *Dispatcher) Stop(ctx context.Context, name string, cause error) bool {
	d.mu.Lock()
	t := d.targets[name]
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

func (d *Dispatcher) Wait() { d.runs.Wait() }

func (d *Dispatcher) Close() {
	d.mu.Lock()
	d.closing = true
	for _, t := range d.targets {
		t.noLater()
	}
	d.letGoWhatCan()
	d.mu.Unlock()
	d.Wait()
}

func (d *Dispatcher) closed() bool {
	if !d.closing {
		return false
	}
	for _, t := range d.targets {
		if t.busy {
			return false
		}
	}
	return true
}
