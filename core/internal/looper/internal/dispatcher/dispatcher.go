package dispatcher

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

type Dispatcher[Why For[Why], Shown any] struct {
	in   In
	most Most

	mu      sync.Mutex
	targets map[string]*target[Why, Shown]
	queue   []*job[Why, Shown]
	working bool
	over    []Listed[Why, Shown]
	changed int64
}

type In struct {
	Going *going.Count
	Under func() context.Context
	Write func(by context.Context, write func(w state.Write) error) error
	Moved func(jobsOf ...string)
}

type Most struct{ Pending, HeldUp int }

func New[Why For[Why], Shown any](in In, most Most) *Dispatcher[Why, Shown] {
	return &Dispatcher[Why, Shown]{in: in, most: most, targets: map[string]*target[Why, Shown]{}}
}

type change[Why any] struct {
	waits   Work[Why]
	since   time.Time
	dropped []Work[Why]
	why     error
}

func (is change[Why]) tells(w state.Write) {
	if is.waits != nil {
		is.waits.Queued(w, is.since)
	}
	for _, lost := range is.dropped {
		lost.Dropped(w, is.why)
	}
}

type target[Why For[Why], Shown any] struct {
	of      string
	under   context.Context
	halt    context.CancelCauseFunc
	idle    chan struct{}
	goes    *job[Why, Shown]
	queued  *job[Why, Shown]
	pending []*job[Why, Shown]
	heldUp  []*job[Why, Shown]
}

func (d *Dispatcher[Why, Shown]) changes(ctx context.Context, of string, change func() change[Why]) error {
	return d.in.Write(ctx, func(w state.Write) error {
		d.LetsGoOfWhatsOver(w, of)
		d.noted(change).tells(w)
		return nil
	})
}

func (d *Dispatcher[Why, Shown]) noted(change func() change[Why]) change[Why] {
	d.mu.Lock()
	defer d.mu.Unlock()
	is := change()
	d.moved()
	return is
}

func (d *Dispatcher[Why, Shown]) moved(jobsOf ...string) {
	d.changed++
	d.in.Moved(jobsOf...)
}

func (d *Dispatcher[Why, Shown]) Shows(_ state.Write, of string, work Work[Why], is *Shown) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, j := range d.targets[of].jobs() {
		if j.work == work && j.shown != is {
			j.shown = is
			d.moved(of)
		}
	}
}

func (d *Dispatcher[Why, Shown]) Changed() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.changed
}

func Takes[Why For[Why], Shown any](ctx context.Context, d *Dispatcher[Why, Shown], of string, why Why, way Way, work Work[Why]) error {
	now := time.Now()
	j := &job[Why, Shown]{of: of, why: why, way: way, work: work, came: now, taken: now}
	return d.in.Write(ctx, func(w state.Write) error {
		if j.work.NothingLeft() {
			return nil
		}
		j.cantBegin = !j.work.MayBegin()
		d.noted(func() change[Why] { return d.place(j) }).tells(w)
		return nil
	})
}

func (d *Dispatcher[Why, Shown]) LetsGoOfWhatsOver(_ state.Write, of string) {
	d.mu.Lock()
	t := d.targets[of]
	if t == nil {
		d.mu.Unlock()
		return
	}
	waits := slices.Concat(t.pending, t.heldUp)
	d.mu.Unlock()
	waits = slices.DeleteFunc(waits, func(j *job[Why, Shown]) bool { return !j.work.NothingLeft() })
	if len(waits) == 0 {
		return
	}
	isOver := func(j *job[Why, Shown]) bool { return slices.Contains(waits, j) }
	d.mu.Lock()
	defer d.mu.Unlock()
	t.pending, t.heldUp = slices.DeleteFunc(t.pending, isOver), slices.DeleteFunc(t.heldUp, isOver)
	d.forgetsIfDone(t)
	d.moved(of)
}

func (d *Dispatcher[Why, Shown]) forgetsIfDone(t *target[Why, Shown]) {
	if len(t.jobs()) == 0 && d.targets[t.of] == t {
		delete(d.targets, t.of)
	}
}

func (t *target[Why, Shown]) isBusy() bool { return t.goes != nil || t.queued != nil }

func (t *target[Why, Shown]) waits() (each []*job[Why, Shown]) {
	if t.queued != nil {
		each = append(each, t.queued)
	}
	return slices.Concat(each, t.pending, t.heldUp)
}

func (d *Dispatcher[Why, Shown]) place(j *job[Why, Shown]) (is change[Why]) {
	t := d.targets[j.of]
	if t == nil {
		t = &target[Why, Shown]{of: j.of}
		d.targets[t.of] = t
	}
	if t.alreadyHas(j) {
		return is
	}
	if w, is := d.joins(t, j); w != nil {
		if at := slices.Index(t.heldUp, w); at >= 0 && !t.isBusy() {
			t.heldUp = slices.Delete(t.heldUp, at, at+1)
			began := d.start(t, w, false)
			is.waits, is.since = began.waits, began.since
		}
		return is
	}
	switch {
	case !t.isBusy():
		return d.start(t, j, false)
	case j.cantBegin:
		return d.holdsUp(t, j)
	}
	for _, waiting := range t.waits() {
		if waiting.way.OnlyLatest && j.way.OnlyLatest {
			is = change[Why]{dropped: []Work[Why]{waiting.work}, why: ErrGaveWay}
			waiting.why, waiting.way, waiting.work, waiting.shown, waiting.taken = j.why, j.way, j.work, j.shown, j.taken
			if waiting == t.queued {
				is.waits, is.since = j.work, waiting.came
			}
			return is
		}
	}
	at := len(t.pending)
	if last := at - 1; last >= 0 && t.pending[last].way.AfterOthers {
		at = last
	}
	if at >= d.most.Pending && !j.way.OnlyLatest {
		return change[Why]{dropped: []Work[Why]{j.work}, why: ErrFull}
	}
	t.pending = slices.Insert(t.pending, at, j)
	return is
}

func (t *target[Why, Shown]) alreadyHas(j *job[Why, Shown]) bool {
	if j.why.Empty() {
		return false
	}
	for _, has := range t.jobs() {
		j.why = j.why.Without(has.why)
	}
	j.work.IsFor(j.why)
	return j.why.Empty()
}

func (d *Dispatcher[Why, Shown]) joins(t *target[Why, Shown], j *job[Why, Shown]) (w *job[Why, Shown], is change[Why]) {
	waits := t.waits()
	at := slices.IndexFunc(waits, func(w *job[Why, Shown]) bool { return w.way.InBatches && j.way.InBatches })
	if at < 0 {
		return nil, is
	}
	w = waits[at]
	all := w.why.And(j.why)
	if j.taken.Before(w.taken) {
		all = j.why.And(w.why)
	}
	latest, older := all.Latest(d.most.HeldUp)
	w.why = latest
	w.work.IsFor(latest)
	if !older.Empty() {
		j.work.IsFor(older)
		is = change[Why]{dropped: []Work[Why]{j.work}, why: ErrTooManyHeldUp}
	}
	return w, is
}

func (d *Dispatcher[Why, Shown]) holdsUp(t *target[Why, Shown], j *job[Why, Shown]) (is change[Why]) {
	j.work = j.work.HeldUp()
	t.heldUp = append(t.heldUp, j)
	slices.SortStableFunc(t.heldUp, func(x, y *job[Why, Shown]) int { return x.taken.Compare(y.taken) })
	if tooMany := len(t.heldUp) - d.most.HeldUp; tooMany > 0 {
		for _, oldest := range t.heldUp[:tooMany] {
			is.dropped = append(is.dropped, oldest.work)
		}
		t.heldUp, is.why = slices.Delete(t.heldUp, 0, tooMany), ErrTooManyHeldUp
	}
	return is
}

func HoldsUp[Why For[Why], Shown any](d *Dispatcher[Why, Shown], of string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[of]
	return t != nil && !t.isBusy() && len(t.heldUp) > 0
}

func GoesOn[Why For[Why], Shown any](ctx context.Context, d *Dispatcher[Why, Shown], of string) error {
	return d.changes(ctx, of, func() (is change[Why]) {
		t := d.targets[of]
		if t == nil || t.isBusy() || len(t.heldUp) == 0 {
			return is
		}
		next := t.heldUp[0]
		t.heldUp = slices.Delete(t.heldUp, 0, 1)
		return d.start(t, next, false)
	})
}

func (d *Dispatcher[Why, Shown]) start(t *target[Why, Shown], j *job[Why, Shown], ownTurn bool) (is change[Why]) {
	if !j.way.OneAtATime {
		d.begins(t, j)
		d.in.Going.Go(func() {
			d.settles(t, d.run(t))
		})
		return is
	}
	if d.working && !ownTurn || len(d.queue) > 0 {
		is = change[Why]{waits: j.work, since: time.Now()}
	}
	t.queued = j
	d.queue = append(d.queue, j)
	if !d.working {
		d.working = true
		d.in.Going.Go(d.work)
	}
	return is
}

func (d *Dispatcher[Why, Shown]) begins(t *target[Why, Shown], j *job[Why, Shown]) {
	t.goes, j.stands = j, Starting
	t.under, t.halt = context.WithCancelCause(d.in.Under())
}

func (d *Dispatcher[Why, Shown]) run(t *target[Why, Shown]) Left {
	defer t.halt(nil)
	return t.goes.work.Does(t.under, func(write func(w state.Write) error) error { return d.starts(t.goes, write) })
}

func (d *Dispatcher[Why, Shown]) starts(j *job[Why, Shown], write func(w state.Write) error) error {
	return d.in.Write(context.Background(), func(w state.Write) error {
		if err := write(w); err != nil {
			return err
		}
		d.LetsGoOfWhatsOver(w, j.of)
		d.mu.Lock()
		defer d.mu.Unlock()
		j.stands = Running
		d.moved()
		return nil
	})
}

func (d *Dispatcher[Why, Shown]) settles(t *target[Why, Shown], left Left) {
	if left.ToDo != nil {
		d.mu.Lock()
		t.isOver()
		ctx := d.in.Under()
		d.mu.Unlock()
		left.ToDo(ctx)
	}
	_ = d.changes(context.Background(), t.of, func() change[Why] { return d.finished(t, left, false) })
}

func (d *Dispatcher[Why, Shown]) work() {
	for t := d.next(nil, Left{}); t != nil; {
		over := t
		if left := d.run(t); left.ToDo != nil {
			d.in.Going.Go(func() { d.settles(over, left) })
			t = d.next(nil, Left{})
		} else {
			t = d.next(over, left)
		}
	}
}

func (d *Dispatcher[Why, Shown]) next(after *target[Why, Shown], left Left) (t *target[Why, Shown]) {
	var of string
	if after != nil {
		of = after.of
	}
	_ = d.changes(context.Background(), of, func() (is change[Why]) {
		if after != nil {
			is = d.finished(after, left, true)
		}
		if d.working = len(d.queue) > 0; d.working {
			goes := slices.MinFunc(d.queue, order)
			d.queue = slices.DeleteFunc(d.queue, func(j *job[Why, Shown]) bool { return j == goes })
			t = d.targets[goes.of]
			t.queued = nil
			d.begins(t, goes)
		}
		return is
	})
	return t
}

func (d *Dispatcher[Why, Shown]) finished(t *target[Why, Shown], left Left, byWorker bool) (is change[Why]) {
	t.isOver()
	d.moved(t.of)
	over := t.goes
	if t.goes = nil; left.StillWaits {
		over.work.IsFor(over.why)
		if w, joining := d.joins(t, over); w != nil {
			w.work = w.work.HeldUp()
			is = joining
		} else {
			is = d.holdsUp(t, over)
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
	is.waits, is.since = began.waits, began.since
	return is
}

func (t *target[Why, Shown]) isOver() {
	if t.under, t.halt = nil, nil; t.idle != nil {
		close(t.idle)
		t.idle = nil
	}
}

func (t *target[Why, Shown]) jobs() []*job[Why, Shown] {
	if t == nil {
		return nil
	}
	if t.goes == nil {
		return t.waits()
	}
	return append([]*job[Why, Shown]{t.goes}, t.waits()...)
}

func (d *Dispatcher[Why, Shown]) Busy(of string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.targets[of]
	return t != nil && t.isBusy()
}

func (d *Dispatcher[Why, Shown]) Drop(ctx context.Context, of string, why error) (dropped int) {
	_ = d.changes(ctx, of, func() change[Why] {
		is := change[Why]{dropped: d.takeOut(of), why: why}
		dropped = len(is.dropped)
		return is
	})
	return dropped
}

func (d *Dispatcher[Why, Shown]) takeOut(of string) (dropped []Work[Why]) {
	t := d.targets[of]
	if t == nil {
		return nil
	}
	for _, j := range t.waits() {
		dropped = append(dropped, j.work)
	}
	d.queue = slices.DeleteFunc(d.queue, func(q *job[Why, Shown]) bool { return q == t.queued })
	t.queued, t.pending, t.heldUp = nil, nil, nil
	d.forgetsIfDone(t)
	d.moved(of)
	return dropped
}

func (d *Dispatcher[Why, Shown]) Stop(ctx context.Context, of string, cause error) bool {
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
