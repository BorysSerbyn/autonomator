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

const (
	MaxPending = 50
	MaxHeldUp  = 1000
)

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
	heldUp  []*Job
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
		j.cantBegin = !j.Work.MayBegin()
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
	waits := slices.Concat(t.pending, t.heldUp)
	d.mu.Unlock()
	waits = slices.DeleteFunc(waits, func(j *Job) bool { return !j.Work.NothingLeft() })
	if len(waits) == 0 {
		return
	}
	isOver := func(j *Job) bool { return slices.Contains(waits, j) }
	d.mu.Lock()
	defer d.mu.Unlock()
	t.pending, t.heldUp = slices.DeleteFunc(t.pending, isOver), slices.DeleteFunc(t.heldUp, isOver)
	d.forgetsIfDone(t)
	d.moved(of)
}

func (d *Dispatcher) forgetsIfDone(t *target) {
	if len(t.jobs()) == 0 && d.targets[t.of] == t {
		delete(d.targets, t.of)
	}
}

func (t *target) isBusy() bool { return t.goes != nil || t.queued != nil }

func (t *target) waits() (each []*Job) {
	if t.queued != nil {
		each = append(each, t.queued)
	}
	return slices.Concat(each, t.pending, t.heldUp)
}

func (d *Dispatcher) place(j *Job) (is Change) {
	t := d.targets[j.of()]
	if t == nil {
		if d.targets == nil {
			d.targets = map[string]*target{}
		}
		t = &target{of: j.of()}
		d.targets[t.of] = t
	}
	if t.alreadyHas(j) {
		return is
	}
	if w, is := t.joins(j); w != nil {
		if at := slices.Index(t.heldUp, w); at >= 0 && !t.isBusy() {
			t.heldUp = slices.Delete(t.heldUp, at, at+1)
			began := d.start(t, w, false)
			is.Waits, is.Since = began.Waits, began.Since
		}
		return is
	}
	switch {
	case !t.isBusy():
		return d.start(t, j, false)
	case j.cantBegin:
		return t.holdsUp(j)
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

func (t *target) alreadyHas(j *Job) bool {
	if j.Why.Origin() != occurrence.OnEvent || j.Why.Empty() {
		return false
	}
	left := j.Why
	for _, has := range t.jobs() {
		if has.Why.Origin() == occurrence.OnEvent {
			left = left.Without(has.Why)
		}
	}
	if left.Len() < j.Why.Len() {
		j.Why = left
		j.Work.IsFor(left)
	}
	return left.Empty()
}

func (t *target) joins(j *Job) (w *Job, is Change) {
	waits := t.waits()
	at := slices.IndexFunc(waits, func(w *Job) bool { return w.Way.InBatches && j.Way.InBatches })
	if at < 0 {
		return nil, is
	}
	w = waits[at]
	all := w.Why.And(j.Why)
	if j.taken.Before(w.taken) {
		all = j.Why.And(w.Why)
	}
	latest, older := all.Latest(MaxHeldUp)
	w.Why = latest
	w.Work.IsFor(latest)
	if !older.Empty() {
		j.Work.IsFor(older)
		is = Change{Dropped: []Work{j.Work}, Why: ErrTooManyHeldUp}
	}
	return w, is
}

func (t *target) holdsUp(j *Job) (is Change) {
	j.Work = j.Work.HeldUp()
	t.heldUp = append(t.heldUp, j)
	slices.SortStableFunc(t.heldUp, func(x, y *Job) int { return x.taken.Compare(y.taken) })
	if tooMany := len(t.heldUp) - MaxHeldUp; tooMany > 0 {
		for _, oldest := range t.heldUp[:tooMany] {
			is.Dropped = append(is.Dropped, oldest.Work)
		}
		t.heldUp, is.Why = slices.Delete(t.heldUp, 0, tooMany), ErrTooManyHeldUp
	}
	return is
}

func (d *Dispatcher) HoldsUp(of string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[of]
	return t != nil && !t.isBusy() && len(t.heldUp) > 0
}

func (d *Dispatcher) GoesOn(ctx context.Context, of string) {
	d.changes(ctx, of, func() (is Change) {
		t := d.targets[of]
		if t == nil || t.isBusy() || len(t.heldUp) == 0 {
			return is
		}
		next := t.heldUp[0]
		t.heldUp = slices.Delete(t.heldUp, 0, 1)
		return d.start(t, next, false)
	})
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

func (d *Dispatcher) run(t *target) (is Went) {
	defer t.halt(nil)
	return t.goes.Work.Does(t.under)
}

func (d *Dispatcher) settles(t *target, went Went) {
	if went.Left != nil {
		d.mu.Lock()
		t.isOver()
		ctx := d.under()
		d.mu.Unlock()
		went.Left(ctx)
	}
	d.changes(context.Background(), t.of, func() Change { return d.finished(t, went, false) })
}

func (d *Dispatcher) work() {
	for t := d.next(nil, Went{}); t != nil; {
		over := t
		if went := d.run(t); went.Left != nil {
			d.Going.Go(func() { d.settles(over, went) })
			t = d.next(nil, Went{})
		} else {
			t = d.next(over, went)
		}
	}
}

func (d *Dispatcher) next(after *target, went Went) (t *target) {
	var of string
	if after != nil {
		of = after.of
	}
	d.changes(context.Background(), of, func() (is Change) {
		if after != nil {
			is = d.finished(after, went, true)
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

func (d *Dispatcher) finished(t *target, went Went, byWorker bool) (is Change) {
	t.isOver()
	d.moved(t.of)
	over := t.goes
	if t.goes = nil; went.StillWaits {
		over.Work.IsFor(over.Why)
		if w, joining := t.joins(over); w != nil {
			w.Work = w.Work.HeldUp()
			is = joining
		} else {
			is = t.holdsUp(over)
		}
	} else {
		d.over = lately(append(d.over, over.listed(Over)))
	}
	if len(t.pending) == 0 {
		d.forgetsIfDone(t)
		return is
	}
	next := t.pending[0]
	t.pending = slices.Delete(t.pending, 0, 1)
	began := d.start(t, next, byWorker)
	is.Waits, is.Since = began.Waits, began.Since
	return is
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
	t := d.targets[of]
	return t != nil && t.isBusy()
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
	d.queue = slices.DeleteFunc(d.queue, func(q *Job) bool { return q == t.queued })
	t.queued, t.pending, t.heldUp = nil, nil, nil
	d.forgetsIfDone(t)
	d.moved(of)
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
