package dispatcher

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

type Queue[Why For[Why], Shown any] struct {
	dispatcher *Dispatcher
	most       Most
	whyDropped WhyDropped

	mu      sync.Mutex
	targets map[string]*target[Why, Shown]
	queued  []*job[Why, Shown]
	working bool
	over    []Listed[Why, Shown]
	changed int64
}

type Most struct{ Pending, HeldUp int }

type WhyDropped struct{ Full, GaveWay, TooManyHeldUp error }

func NewQueue[Why For[Why], Shown any](of *Dispatcher, most Most, why WhyDropped) *Queue[Why, Shown] {
	return &Queue[Why, Shown]{dispatcher: of, most: most, whyDropped: why, targets: map[string]*target[Why, Shown]{}}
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

func (q *Queue[Why, Shown]) changes(ctx context.Context, of string, change func() change[Why]) error {
	return q.dispatcher.Write(ctx, func(w state.Write) error {
		q.LetsGoOfWhatsOver(w, of)
		q.noted(change).tells(w)
		return nil
	})
}

func (q *Queue[Why, Shown]) noted(change func() change[Why]) change[Why] {
	q.mu.Lock()
	defer q.mu.Unlock()
	is := change()
	q.moved()
	return is
}

func (q *Queue[Why, Shown]) moved(jobsOf ...string) {
	q.changed++
	q.dispatcher.Moved(jobsOf...)
}

func (q *Queue[Why, Shown]) Shows(_ state.Write, of string, work Work[Why], is *Shown) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.targets[of].jobs() {
		if j.work == work && j.shown != is {
			j.shown = is
			q.moved(of)
		}
	}
}

func (q *Queue[Why, Shown]) Changed() int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.changed
}

func (q *Queue[Why, Shown]) Job(of string, why Why, way Way, work Work[Why]) Job {
	return Job{taken: func(ctx context.Context) error {
		now := time.Now()
		return q.takes(ctx, &job[Why, Shown]{of: of, why: why, way: way, work: work, came: now, taken: now})
	}}
}

func (q *Queue[Why, Shown]) takes(ctx context.Context, j *job[Why, Shown]) error {
	return q.dispatcher.Write(ctx, func(w state.Write) error {
		if j.work.NothingLeft() {
			return nil
		}
		j.cantBegin = !j.work.MayBegin()
		q.noted(func() change[Why] { return q.place(j) }).tells(w)
		return nil
	})
}

func (q *Queue[Why, Shown]) LetsGoOfWhatsOver(_ state.Write, of string) {
	q.mu.Lock()
	t := q.targets[of]
	if t == nil {
		q.mu.Unlock()
		return
	}
	waits := slices.Concat(t.pending, t.heldUp)
	q.mu.Unlock()
	waits = slices.DeleteFunc(waits, func(j *job[Why, Shown]) bool { return !j.work.NothingLeft() })
	if len(waits) == 0 {
		return
	}
	isOver := func(j *job[Why, Shown]) bool { return slices.Contains(waits, j) }
	q.mu.Lock()
	defer q.mu.Unlock()
	t.pending, t.heldUp = slices.DeleteFunc(t.pending, isOver), slices.DeleteFunc(t.heldUp, isOver)
	q.forgetsIfDone(t)
	q.moved(of)
}

func (q *Queue[Why, Shown]) forgetsIfDone(t *target[Why, Shown]) {
	if len(t.jobs()) == 0 && q.targets[t.of] == t {
		delete(q.targets, t.of)
	}
}

func (t *target[Why, Shown]) isBusy() bool { return t.goes != nil || t.queued != nil }

func (t *target[Why, Shown]) waits() (each []*job[Why, Shown]) {
	if t.queued != nil {
		each = append(each, t.queued)
	}
	return slices.Concat(each, t.pending, t.heldUp)
}

func (q *Queue[Why, Shown]) place(j *job[Why, Shown]) (is change[Why]) {
	t := q.targets[j.of]
	if t == nil {
		t = &target[Why, Shown]{of: j.of}
		q.targets[t.of] = t
	}
	if t.alreadyHas(j) {
		return is
	}
	if w, is := q.joins(t, j); w != nil {
		if at := slices.Index(t.heldUp, w); at >= 0 && !t.isBusy() {
			t.heldUp = slices.Delete(t.heldUp, at, at+1)
			began := q.start(t, w, false)
			is.waits, is.since = began.waits, began.since
		}
		return is
	}
	switch {
	case !t.isBusy():
		return q.start(t, j, false)
	case j.cantBegin:
		return q.holdsUp(t, j)
	}
	for _, waiting := range t.waits() {
		if waiting.way.OnlyLatest && j.way.OnlyLatest {
			is = change[Why]{dropped: []Work[Why]{waiting.work}, why: q.whyDropped.GaveWay}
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
	if at >= q.most.Pending && !j.way.OnlyLatest {
		return change[Why]{dropped: []Work[Why]{j.work}, why: q.whyDropped.Full}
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

func (q *Queue[Why, Shown]) joins(t *target[Why, Shown], j *job[Why, Shown]) (w *job[Why, Shown], is change[Why]) {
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
	latest, older := all.Latest(q.most.HeldUp)
	w.why = latest
	w.work.IsFor(latest)
	if !older.Empty() {
		j.work.IsFor(older)
		is = change[Why]{dropped: []Work[Why]{j.work}, why: q.whyDropped.TooManyHeldUp}
	}
	return w, is
}

func (q *Queue[Why, Shown]) holdsUp(t *target[Why, Shown], j *job[Why, Shown]) (is change[Why]) {
	j.work = j.work.HeldUp()
	t.heldUp = append(t.heldUp, j)
	slices.SortStableFunc(t.heldUp, func(x, y *job[Why, Shown]) int { return x.taken.Compare(y.taken) })
	if tooMany := len(t.heldUp) - q.most.HeldUp; tooMany > 0 {
		for _, oldest := range t.heldUp[:tooMany] {
			is.dropped = append(is.dropped, oldest.work)
		}
		t.heldUp, is.why = slices.Delete(t.heldUp, 0, tooMany), q.whyDropped.TooManyHeldUp
	}
	return is
}

func (q *Queue[Why, Shown]) holdsSomethingUp(of string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	t := q.targets[of]
	return t != nil && !t.isBusy() && len(t.heldUp) > 0
}

func (q *Queue[Why, Shown]) GoesOn(of string) Job {
	if !q.holdsSomethingUp(of) {
		return Job{}
	}
	return Job{taken: func(ctx context.Context) error { return q.goesOn(ctx, of) }}
}

func (q *Queue[Why, Shown]) goesOn(ctx context.Context, of string) error {
	return q.changes(ctx, of, func() (is change[Why]) {
		t := q.targets[of]
		if t == nil || t.isBusy() || len(t.heldUp) == 0 {
			return is
		}
		next := t.heldUp[0]
		t.heldUp = slices.Delete(t.heldUp, 0, 1)
		return q.start(t, next, false)
	})
}

func (q *Queue[Why, Shown]) start(t *target[Why, Shown], j *job[Why, Shown], ownTurn bool) (is change[Why]) {
	if !j.way.OneAtATime {
		q.begins(t, j)
		q.dispatcher.Going.Go(func() {
			q.settles(t, q.run(t))
		})
		return is
	}
	if q.working && !ownTurn || len(q.queued) > 0 {
		is = change[Why]{waits: j.work, since: time.Now()}
	}
	t.queued = j
	q.queued = append(q.queued, j)
	if !q.working {
		q.working = true
		q.dispatcher.Going.Go(q.work)
	}
	return is
}

func (q *Queue[Why, Shown]) begins(t *target[Why, Shown], j *job[Why, Shown]) {
	t.goes, j.stands = j, Starting
	t.under, t.halt = context.WithCancelCause(q.dispatcher.Under())
}

func (q *Queue[Why, Shown]) run(t *target[Why, Shown]) Left {
	defer t.halt(nil)
	return t.goes.work.Does(t.under, func(write func(w state.Write) error) error { return q.starts(t.goes, write) })
}

func (q *Queue[Why, Shown]) starts(j *job[Why, Shown], write func(w state.Write) error) error {
	return q.dispatcher.Write(context.Background(), func(w state.Write) error {
		if err := write(w); err != nil {
			return err
		}
		q.LetsGoOfWhatsOver(w, j.of)
		q.mu.Lock()
		defer q.mu.Unlock()
		j.stands = Running
		q.moved()
		return nil
	})
}

func (q *Queue[Why, Shown]) settles(t *target[Why, Shown], left Left) {
	if left.ToDo != nil {
		q.mu.Lock()
		t.isOver()
		ctx := q.dispatcher.Under()
		q.mu.Unlock()
		left.ToDo(ctx)
	}
	_ = q.changes(context.Background(), t.of, func() change[Why] { return q.finished(t, left, false) })
}

func (q *Queue[Why, Shown]) work() {
	for t := q.next(nil, Left{}); t != nil; {
		over := t
		if left := q.run(t); left.ToDo != nil {
			q.dispatcher.Going.Go(func() { q.settles(over, left) })
			t = q.next(nil, Left{})
		} else {
			t = q.next(over, left)
		}
	}
}

func (q *Queue[Why, Shown]) next(after *target[Why, Shown], left Left) (t *target[Why, Shown]) {
	var of string
	if after != nil {
		of = after.of
	}
	_ = q.changes(context.Background(), of, func() (is change[Why]) {
		if after != nil {
			is = q.finished(after, left, true)
		}
		if q.working = len(q.queued) > 0; q.working {
			goes := slices.MinFunc(q.queued, order)
			q.queued = slices.DeleteFunc(q.queued, func(j *job[Why, Shown]) bool { return j == goes })
			t = q.targets[goes.of]
			t.queued = nil
			q.begins(t, goes)
		}
		return is
	})
	return t
}

func (q *Queue[Why, Shown]) finished(t *target[Why, Shown], left Left, byWorker bool) (is change[Why]) {
	t.isOver()
	q.moved(t.of)
	over := t.goes
	if t.goes = nil; left.StillWaits {
		over.work.IsFor(over.why)
		if w, joining := q.joins(t, over); w != nil {
			w.work = w.work.HeldUp()
			is = joining
		} else {
			is = q.holdsUp(t, over)
		}
	} else {
		q.over = lately(append(q.over, over.listed(Over)))
	}
	if len(t.pending) == 0 {
		q.forgetsIfDone(t)
		return is
	}
	next := t.pending[0]
	t.pending = slices.Delete(t.pending, 0, 1)
	began := q.start(t, next, byWorker)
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

func (q *Queue[Why, Shown]) Busy(of string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	t := q.targets[of]
	return t != nil && t.isBusy()
}

func (q *Queue[Why, Shown]) Drop(ctx context.Context, of string, why error) (dropped int) {
	_ = q.changes(ctx, of, func() change[Why] {
		is := change[Why]{dropped: q.takeOut(of), why: why}
		dropped = len(is.dropped)
		return is
	})
	return dropped
}

func (q *Queue[Why, Shown]) takeOut(of string) (dropped []Work[Why]) {
	t := q.targets[of]
	if t == nil {
		return nil
	}
	for _, j := range t.waits() {
		dropped = append(dropped, j.work)
	}
	q.queued = slices.DeleteFunc(q.queued, func(j *job[Why, Shown]) bool { return j == t.queued })
	t.queued, t.pending, t.heldUp = nil, nil, nil
	q.forgetsIfDone(t)
	q.moved(of)
	return dropped
}

func (q *Queue[Why, Shown]) Stop(ctx context.Context, of string, cause error) bool {
	q.mu.Lock()
	t := q.targets[of]
	if t == nil || t.halt == nil {
		q.mu.Unlock()
		return false
	}
	t.halt(cause)
	if t.idle == nil {
		t.idle = make(chan struct{})
	}
	idle := t.idle
	q.mu.Unlock()
	select {
	case <-idle:
	case <-ctx.Done():
	}
	return true
}
