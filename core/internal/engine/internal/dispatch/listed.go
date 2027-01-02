package dispatch

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Standing string

const (
	Goes   Standing = "goes"
	Queued Standing = "queued"
	Held   Standing = "held"
	Over   Standing = "over"
)

const (
	Lately     = 10 * time.Second
	mostLately = 20
)

type Listed struct {
	Taken     time.Time
	Standing  Standing
	HeldUp    bool
	Place     int
	Why       occurrence.Actual
	Came      time.Time
	LateAfter time.Time
	Work      Work
	Line      *history.Entry
}

func (j *Job) listed(as Standing) Listed {
	is := Listed{Taken: j.taken, Standing: as, Why: j.Why, Came: j.at, Work: j.Work, Line: j.line}
	if j.Way.StaleAfter != 0 && !j.Why.CatchesUp() {
		is.LateAfter = j.goesStaleAt()
	}
	return is
}

func lately(over []Listed) []Listed {
	return slices.DeleteFunc(slices.Clone(over[max(0, len(over)-mostLately):]), func(was Listed) bool { return time.Since(was.Taken) >= Lately })
}

func (d *Dispatcher) Jobs() []Listed {
	d.mu.Lock()
	defer d.mu.Unlock()
	var goes, queued, held []Listed
	for _, t := range d.targets {
		if t.goes != nil {
			goes = append(goes, t.goes.listed(Goes))
		}
		for _, j := range t.pending {
			held = append(held, j.listed(Held))
		}
		for _, j := range t.heldUp {
			is := j.listed(Held)
			is.HeldUp = true
			held = append(held, is)
		}
	}
	for i, j := range slices.SortedFunc(slices.Values(d.queue), order) {
		queued = append(queued, j.listed(Queued))
		queued[i].Place = i + 1
	}
	byTaken := func(a, b Listed) int { return a.Taken.Compare(b.Taken) }
	slices.SortFunc(goes, byTaken)
	slices.SortFunc(held, byTaken)
	return slices.Concat(goes, queued, held, lately(d.over))
}
