package dispatch

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const MaxPending = 50

type Dispatcher struct {
	Going   *going.Count
	Applies func(ctx context.Context, change func() Change)
	Tells   func(shownOf ...string)

	mu      sync.Mutex
	ctx     context.Context
	targets map[string]*target
	queue   []*Job
	working bool
	over    []Listed
	changed int64
}

type Change struct {
	Waits   Work
	Since   time.Time
	Dropped []Work
	Why     error
}

type target struct {
	of      string
	under   context.Context
	halt    context.CancelCauseFunc
	idle    chan struct{}
	goes    *Job
	queued  *Job
	pending []*Job
}

func (d *Dispatcher) RunsUnder(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ctx = ctx
}

func (d *Dispatcher) Stops() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.under().Err() != nil
}

func (d *Dispatcher) under() context.Context { return cmp.Or(d.ctx, context.Background()) }

func (d *Dispatcher) changes(ctx context.Context, of string, change func() Change) {
	d.Applies(ctx, func() Change {
		d.LetsGoOfWhatsOver(of)
		return d.noted(change)
	})
}

func (d *Dispatcher) noted(change func() Change) Change {
	d.mu.Lock()
	defer d.mu.Unlock()
	is := change()
	d.moved()
	return is
}

func (d *Dispatcher) moved(shownOf ...string) {
	d.changed++
	d.Tells(shownOf...)
}

func (d *Dispatcher) Changed() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.changed
}

func (d *Dispatcher) Take(ctx context.Context, j Job) error {
	if j.atOnce != nil {
		return j.atOnce(ctx)
	}
	j.at = time.Now()
	j.taken = j.at
	d.Applies(ctx, func() Change {
		if j.Work.NothingLeft() {
			return Change{}
		}
		return d.noted(func() Change { return d.place(&j) })
	})
	return nil
}

func (d *Dispatcher) LetsGoOfWhatsOver(of string) {
	d.mu.Lock()
	t := d.targets[of]
	if t == nil {
		d.mu.Unlock()
		return
	}
	pending := slices.Clone(t.pending)
	d.mu.Unlock()
	left := slices.DeleteFunc(slices.Clone(pending), func(j *Job) bool { return j.Work.NothingLeft() })
	if len(left) == len(pending) {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	t.pending = left
	d.moved(of)
}

func (t *target) waits() []*Job {
	if t.queued == nil {
		return slices.Clone(t.pending)
	}
	return append([]*Job{t.queued}, t.pending...)
}

func (d *Dispatcher) place(j *Job) (is Change) {
	t := d.targets[j.of()]
	if t == nil {
		if d.targets == nil {
			d.targets = map[string]*target{}
		}
		t = &target{of: j.of()}
		d.targets[t.of] = t
		return d.start(t, j, false)
	}
	for _, waiting := range t.waits() {
		if waiting.Way.OnlyLatest && j.Way.OnlyLatest {
			is = Change{Dropped: []Work{waiting.Work}, Why: ErrGaveWay}
			waiting.Why, waiting.Way, waiting.Work, waiting.taken = j.Why, j.Way, j.Work, j.taken
			if waiting == t.queued {
				is.Waits, is.Since = j.Work, waiting.at
			}
			return is
		}
	}
	at := len(t.pending)
	if last := at - 1; last >= 0 && t.pending[last].Why.CatchesUp() {
		at = last
	}
	if at >= MaxPending && !j.Way.OnlyLatest {
		return Change{Dropped: []Work{j.Work}, Why: ErrFull}
	}
	t.pending = slices.Insert(t.pending, at, j)
	return is
}

func (d *Dispatcher) start(t *target, j *Job, ownTurn bool) (is Change) {
	if !j.Way.OneAtATime {
		d.begins(t, j)
		d.Going.Go(func() {
			d.settles(t, d.run(t))
		})
		return is
	}
	if d.working && !ownTurn || len(d.queue) > 0 {
		is = Change{Waits: j.Work, Since: time.Now()}
	}
	t.queued = j
	d.queue = append(d.queue, j)
	if !d.working {
		d.working = true
		d.Going.Go(d.work)
	}
	return is
}

func (d *Dispatcher) begins(t *target, j *Job) {
	t.goes = j
	t.under, t.halt = context.WithCancelCause(d.under())
}

func (d *Dispatcher) run(t *target) (left func(ctx context.Context)) {
	defer t.halt(nil)
	return t.goes.Work.Does(t.under)
}

func (d *Dispatcher) settles(t *target, left func(ctx context.Context)) {
	if left != nil {
		d.mu.Lock()
		t.isOver()
		ctx := d.under()
		d.mu.Unlock()
		left(ctx)
	}
	d.changes(context.Background(), t.of, func() Change { return d.finished(t, false) })
}

func (d *Dispatcher) work() {
	for t := d.next(nil); t != nil; {
		over := t
		if left := d.run(t); left != nil {
			d.Going.Go(func() { d.settles(over, left) })
			t = d.next(nil)
		} else {
			t = d.next(over)
		}
	}
}

func (d *Dispatcher) next(after *target) (t *target) {
	var of string
	if after != nil {
		of = after.of
	}
	d.changes(context.Background(), of, func() (is Change) {
		if after != nil {
			is = d.finished(after, true)
		}
		if d.working = len(d.queue) > 0; d.working {
			goes := slices.MinFunc(d.queue, order)
			d.queue = slices.DeleteFunc(d.queue, func(j *Job) bool { return j == goes })
			t = d.targets[goes.of()]
			t.queued = nil
			d.begins(t, goes)
		}
		return is
	})
	return t
}

func (d *Dispatcher) finished(t *target, byWorker bool) (is Change) {
	t.isOver()
	d.moved(t.of)
	d.over = lately(append(d.over, t.goes.listed(Over)))
	t.goes = nil
	if len(t.pending) == 0 {
		delete(d.targets, t.of)
		return is
	}
	next := t.pending[0]
	t.pending = slices.Delete(t.pending, 0, 1)
	return d.start(t, next, byWorker)
}

func (t *target) isOver() {
	if t.under, t.halt = nil, nil; t.idle != nil {
		close(t.idle)
		t.idle = nil
	}
}

func (t *target) jobs() []*Job {
	if t == nil {
		return nil
	}
	if t.goes == nil {
		return t.waits()
	}
	return append([]*Job{t.goes}, t.waits()...)
}

func (d *Dispatcher) Busy(of string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.targets[of] != nil
}

func (d *Dispatcher) Waits(of string, is func(Work) bool) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[of]
	return t != nil && slices.ContainsFunc(t.waits(), func(j *Job) bool { return is(j.Work) })
}

func (d *Dispatcher) Whys(of string) (each []occurrence.Actual) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, j := range d.targets[of].jobs() {
		each = append(each, j.Why)
	}
	return each
}

func (d *Dispatcher) Goes(of string) (why occurrence.Actual, goes bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if t := d.targets[of]; t != nil && t.goes != nil {
		return t.goes.Why, true
	}
	return why, false
}

func (d *Dispatcher) GoesAs(of string) (work Work, line *history.Entry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if t := d.targets[of]; t != nil && t.goes != nil {
		return t.goes.Work, t.goes.line
	}
	return nil, nil
}

func (d *Dispatcher) Shows(of string, work Work, line *history.Entry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var shownOf []string
	for _, j := range d.targets[of].jobs() {
		if j.Work == work && j.line != line {
			j.line, shownOf = line, []string{of}
		}
	}
	d.moved(shownOf...)
}

func (d *Dispatcher) Shown(of string) (lines []*history.Entry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, j := range d.targets[of].jobs() {
		if j.line != nil {
			lines = append(lines, j.line)
		}
	}
	return lines
}

func (d *Dispatcher) Drop(ctx context.Context, of string, why error) (dropped int) {
	d.changes(ctx, of, func() Change {
		is := Change{Dropped: d.takeOut(of), Why: why}
		dropped = len(is.Dropped)
		return is
	})
	return dropped
}

func (d *Dispatcher) takeOut(of string) (dropped []Work) {
	t := d.targets[of]
	if t == nil {
		return nil
	}
	for _, j := range t.waits() {
		dropped = append(dropped, j.Work)
	}
	t.pending = nil
	d.moved(of)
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
