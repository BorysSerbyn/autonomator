package dispatcher

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

var (
	ErrHeld  = errors.New("it's held")
	ErrStops = errors.New("the app stops")
)

type Queue[Is any] struct {
	dispatcher *Dispatcher

	mu      sync.Mutex
	jobs    []*job[Is]
	over    []Listed[Is]
	changed int64
}

func NewQueue[Is any](of *Dispatcher) *Queue[Is] {
	q := &Queue[Is]{dispatcher: of}
	of.queues = append(of.queues, q)
	return q
}

func (q *Queue[Is]) Job(queues func(w state.Write) error) Job {
	return AtOnce(func(ctx context.Context) error { return q.dispatcher.Write(ctx, queues) })
}

func (q *Queue[Is]) Queues(_ state.Write, is Queued[Is]) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = append(q.jobs, &job[Is]{Listed: Listed[Is]{Queued: is, Came: time.Now(), Standing: Pending}, over: make(chan struct{})})
	q.movesOn(is.Of)
}

func (q *Queue[Is]) Holds(_ state.Write, name, why string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.named(name)
	if j == nil || j.Standing == Running || j.Standing == Over || j.Held == why {
		return
	}
	j.Held, j.waitsAnew = why, j.waitsAnew || j.hasItsTurn
	q.movesOn(j.Of)
}

func (q *Queue[Is]) Removes(_ state.Write, name string, why error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if j := q.named(name); j != nil {
		q.removes(j, why)
		q.movesOn(j.Of)
	}
}

func (q *Queue[Is]) Says(_ state.Write, name string, is Is) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if j := q.named(name); j != nil {
		j.Is = is
		q.moved(j.Of)
	}
}

func (q *Queue[Is]) Stops(ctx context.Context, name string, why error) (there bool) {
	var j *job[Is]
	_ = q.changes(ctx, func() {
		if j = q.named(name); j != nil {
			q.removes(j, why)
			q.movesOn(j.Of)
		}
	})
	if j == nil {
		return false
	}
	select {
	case <-j.over:
	case <-ctx.Done():
	}
	return true
}

func (q *Queue[Is]) Changed() int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.changed
}

func (q *Queue[Is]) changes(ctx context.Context, change func()) error {
	return q.dispatcher.Write(ctx, func(state.Write) error {
		q.mu.Lock()
		defer q.mu.Unlock()
		change()
		return nil
	})
}

func (q *Queue[Is]) moved(of string) {
	q.changed++
	q.dispatcher.Moved(of)
}

func (q *Queue[Is]) named(name string) *job[Is] {
	if at := slices.IndexFunc(q.jobs, func(j *job[Is]) bool { return j.Name == name }); at >= 0 {
		return q.jobs[at]
	}
	return nil
}

func (q *Queue[Is]) removes(j *job[Is], why error) {
	switch {
	case j.hasItsTurn:
		j.halt(why)
	case j.Standing != Over:
		j.Standing, j.Why = Over, why
		q.dispatcher.IsOver(j.Of)
		q.dispatcher.Going.Go(func() { q.ends(j) })
	}
}

func (q *Queue[Is]) stops() {
	_ = q.changes(context.Background(), func() { q.letsGoOfWhatWaits() })
}

func (q *Queue[Is]) letsGoOfWhatWaits() {
	for _, j := range q.jobs {
		if j.waits() {
			q.removes(j, ErrStops)
			q.moved(j.Of)
		}
	}
}

func (q *Queue[Is]) movesOn(of string) {
	q.moved(of)
	if q.dispatcher.stops() {
		q.letsGoOfWhatWaits()
		return
	}
	for _, j := range q.next() {
		j.hasItsTurn, j.Standing = true, Starting
		j.under, j.halt = context.WithCancelCause(q.dispatcher.Under())
		q.dispatcher.Going.Go(func() { q.goes(j, j.under, j.halt) })
		q.moved(j.Of)
	}
}

func (q *Queue[Is]) next() (each []*job[Is]) {
	first := q.inLine()
	isTaken := slices.ContainsFunc(q.jobs, func(j *job[Is]) bool { return j.hasItsTurn && j.Way.OneAtATime })
	if len(first) > 0 && !isTaken {
		each = append(each, first[0])
	}
	for _, j := range q.nextOfEach() {
		if !j.Way.OneAtATime {
			each = append(each, j)
		}
	}
	return each
}

func (q *Queue[Is]) inLine() (line []*job[Is]) {
	for _, j := range q.nextOfEach() {
		if j.Way.OneAtATime {
			line = append(line, j)
		}
	}
	slices.SortStableFunc(line, order)
	return line
}

func (q *Queue[Is]) nextOfEach() (each []*job[Is]) {
	at, isBusy := map[string]int{}, map[string]bool{}
	for _, j := range q.jobs {
		isBusy[j.Of] = isBusy[j.Of] || j.hasItsTurn
	}
	for _, j := range q.jobs {
		if isBusy[j.Of] || !j.waits() || j.Held != "" {
			continue
		}
		if i, another := at[j.Of]; !another {
			at[j.Of], each = len(each), append(each, j)
		} else if each[i].Way.AfterOthers && !j.Way.AfterOthers {
			each[i] = j
		}
	}
	return each
}

func (q *Queue[Is]) goes(j *job[Is], under context.Context, halt context.CancelCauseFunc) {
	defer halt(nil)
	err := j.Work.Does(under, func() error { return q.starts(j) })
	isOver := true
	_ = q.changes(context.Background(), func() {
		switch off := q.isOff(j); {
		case j.Standing == Running:
			j.Why = err
		case errors.Is(off, ErrHeld):
			isOver = false
			j.hasItsTurn, j.waitsAnew, j.Standing = false, false, Pending
			q.movesOn(j.Of)
			return
		default:
			j.Why = cmp.Or(off, err)
		}
		j.Standing = Over
	})
	if isOver {
		q.ends(j)
	}
}

func (q *Queue[Is]) isOff(j *job[Is]) error {
	switch {
	case q.dispatcher.stops():
		return ErrStops
	case j.under.Err() != nil:
		return context.Cause(j.under)
	case j.waitsAnew:
		return ErrHeld
	}
	return nil
}

func (q *Queue[Is]) starts(j *job[Is]) (err error) {
	_ = q.changes(context.Background(), func() {
		if err = q.isOff(j); err == nil {
			j.Standing = AboutToStart
		}
	})
	if err != nil {
		return err
	}
	unheard := q.dispatcher.Heard(j.Of)
	_ = q.changes(context.Background(), func() {
		if unheard != nil && !j.waitsAnew {
			j.Held, j.waitsAnew = unheard.Error(), true
		}
		if err = q.isOff(j); err == nil {
			j.Standing = Running
		}
		q.moved(j.Of)
	})
	return err
}

func (q *Queue[Is]) ends(j *job[Is]) {
	_ = q.dispatcher.Heard(j.Of)
	_ = q.changes(context.Background(), func() {
		q.jobs = slices.DeleteFunc(q.jobs, func(is *job[Is]) bool { return is == j })
		q.over = lately(append(q.over, j.Listed))
		q.movesOn(j.Of)
	})
	j.Work.IsOver(j.Why)
	close(j.over)
}
