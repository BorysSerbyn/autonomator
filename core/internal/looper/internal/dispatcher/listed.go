package dispatcher

import (
	"cmp"
	"slices"
	"time"
)

type Standing string

const (
	Starting Standing = "starting"
	Running  Standing = "running"
	Queued   Standing = "queued"
	Pending  Standing = "pending"
	HeldUp   Standing = "held up"
	Over     Standing = "over"
)

const (
	Lately     = 10 * time.Second
	mostLately = 20
)

type Listed[Why For[Why]] struct {
	Taken     time.Time
	Standing  Standing
	Place     int
	Why       Why
	Came      time.Time
	LateAfter time.Time
	Work      Work[Why]
}

func (is Listed[Why]) Goes() bool { return is.Standing == Starting || is.Standing == Running }

func (is Listed[Why]) Waits() bool { return !is.Goes() && is.Standing != Over }

func (j *job[Why]) listed(as Standing) Listed[Why] {
	is := Listed[Why]{Taken: j.taken, Standing: as, Why: j.why, Came: j.came, Work: j.work}
	if j.way.StaleAfter != 0 {
		is.LateAfter = j.goesStaleAt()
	}
	return is
}

func lately[Why For[Why]](over []Listed[Why]) []Listed[Why] {
	return slices.DeleteFunc(slices.Clone(over[max(0, len(over)-mostLately):]), func(was Listed[Why]) bool { return time.Since(was.Taken) >= Lately })
}

func (d *Dispatcher[Why]) Jobs() []Listed[Why] {
	d.mu.Lock()
	defer d.mu.Unlock()
	var goes, queued, waits []Listed[Why]
	for _, t := range d.targets {
		for _, is := range d.listed(t) {
			switch {
			case is.Goes():
				goes = append(goes, is)
			case is.Standing == Queued:
				queued = append(queued, is)
			default:
				waits = append(waits, is)
			}
		}
	}
	byTaken := func(a, b Listed[Why]) int { return a.Taken.Compare(b.Taken) }
	slices.SortFunc(goes, byTaken)
	slices.SortFunc(queued, func(a, b Listed[Why]) int { return cmp.Compare(a.Place, b.Place) })
	slices.SortFunc(waits, byTaken)
	return slices.Concat(goes, queued, waits, lately(d.over))
}

func (d *Dispatcher[Why]) JobsOf(of string) []Listed[Why] {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.listed(d.targets[of])
}

func (d *Dispatcher[Why]) listed(t *target[Why]) (each []Listed[Why]) {
	if t == nil {
		return nil
	}
	if t.goes != nil {
		each = append(each, t.goes.listed(t.goes.stands))
	}
	if t.queued != nil {
		is := t.queued.listed(Queued)
		is.Place = 1
		for _, other := range d.queue {
			if order(other, t.queued) < 0 {
				is.Place++
			}
		}
		each = append(each, is)
	}
	for _, j := range t.pending {
		each = append(each, j.listed(Pending))
	}
	for _, j := range t.heldUp {
		each = append(each, j.listed(HeldUp))
	}
	return each
}
