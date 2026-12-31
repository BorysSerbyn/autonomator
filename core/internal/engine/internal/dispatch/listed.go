package dispatch

import (
	"cmp"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Standing int

const (
	Goes Standing = iota
	Queued
	Held
	Over
)

const (
	Lately     = 10 * time.Second
	mostLately = 20
)

type Listed struct {
	Taken     time.Time
	Standing  Standing
	Place     int
	From      string
	Why       occurrence.Actual
	Came      time.Time
	LateAfter time.Time
	Work      Work
	Line      *history.Entry
}

func (j *Job) listed(as Standing) Listed {
	is := Listed{Taken: j.taken, Standing: as, From: j.From, Why: j.Why, Came: j.at}
	if as == Over {
		return is
	}
	if is.Work, is.Line = j.Work, j.line; j.Way.StaleAfter != 0 && !j.Why.CatchesUp() {
		is.LateAfter = j.goesStaleAt()
	}
	return is
}

func (d *Dispatcher) lately() (over []Listed) {
	for _, was := range d.over[max(0, len(d.over)-mostLately):] {
		if time.Since(was.Taken) < Lately {
			over = append(over, was)
		}
	}
	return over
}

func (d *Dispatcher) Jobs() []Listed {
	d.mu.Lock()
	defer d.mu.Unlock()
	all := d.lately()
	for i, j := range slices.SortedFunc(slices.Values(d.queue), order) {
		is := j.listed(Queued)
		is.Place = i + 1
		all = append(all, is)
	}
	for _, t := range d.targets {
		if t.goes != nil {
			all = append(all, t.goes.listed(Goes))
		}
		for _, j := range t.pending {
			all = append(all, j.listed(Held))
		}
	}
	slices.SortFunc(all, func(a, b Listed) int {
		return cmp.Or(cmp.Compare(a.Standing, b.Standing), cmp.Compare(a.Place, b.Place), a.Taken.Compare(b.Taken))
	})
	return all
}
