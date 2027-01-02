package dispatcher

import (
	"cmp"
	"slices"
	"time"
)

type Standing string

const (
	Pending      Standing = "pending"
	InLine       Standing = "in line"
	Held         Standing = "held"
	Starting     Standing = "starting"
	AboutToStart Standing = "about to start"
	Running      Standing = "running"
	Over         Standing = "over"
)

const (
	Lately     = 10 * time.Second
	mostLately = 20
)

type Listed[Is any] struct {
	Queued[Is]
	Came     time.Time
	Standing Standing
	Place    int
	Why      error
}

func (is Listed[Is]) HasItsTurn() bool {
	return is.Standing == Starting || is.Standing == AboutToStart || is.Standing == Running
}

func (is Listed[Is]) HasntStarted() bool {
	return is.Standing != AboutToStart && is.Standing != Running && is.Standing != Over
}

func lately[Is any](over []Listed[Is]) []Listed[Is] {
	return slices.DeleteFunc(slices.Clone(over[max(0, len(over)-mostLately):]), func(was Listed[Is]) bool { return time.Since(was.Came) >= Lately })
}

func (q *Queue[Is]) Jobs() []Listed[Is] {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append(q.listed(func(*job[Is]) bool { return true }), lately(q.over)...)
}

func (q *Queue[Is]) JobsOf(of string) []Listed[Is] {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.listed(func(j *job[Is]) bool { return j.Of == of })
}

func (q *Queue[Is]) listed(which func(j *job[Is]) bool) (each []Listed[Is]) {
	line := q.inLine()
	for _, j := range q.jobs {
		if !which(j) {
			continue
		}
		is := j.Listed
		if is.Place = slices.Index(line, j) + 1; is.Place > 0 {
			is.Standing = InLine
		} else if j.waits() && j.Held != "" {
			is.Standing = Held
		}
		each = append(each, is)
	}
	slices.SortStableFunc(each, func(a, b Listed[Is]) int {
		return cmp.Or(cmp.Compare(a.rank(), b.rank()), cmp.Compare(a.Place, b.Place))
	})
	return each
}

func (is Listed[Is]) rank() int {
	switch {
	case is.HasItsTurn():
		return 0
	case is.Place > 0:
		return 1
	case is.Standing == Over:
		return 4
	case is.Way.AfterOthers:
		return 3
	}
	return 2
}
