package passing

import (
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Change struct {
	Began time.Time
	Of    []string
	Ran   []Ran
	Told  []string
	Quiet bool
}

type Ran struct {
	Evaluator   string
	At          time.Time
	Moved       bool
	Was, Health runstatus.Health
}

func (r Ran) TurnedRed() bool {
	return r.Moved && r.Was != runstatus.HealthError && r.Health == runstatus.HealthError
}

func (c *Change) Through(r Ran) {
	if r.Moved || !slices.ContainsFunc(c.Ran, func(was Ran) bool { return was.Evaluator == r.Evaluator }) {
		c.Ran = append(c.Ran, r)
	}
}

func SoFar(changes []*Change) []Change {
	are := make([]Change, len(changes))
	for i, c := range changes {
		are[i] = Change{Began: c.Began, Of: c.Of, Ran: slices.Clip(c.Ran)}
	}
	return are
}

func Longest(changes, more []Change) []Change {
	for _, c := range more {
		if at := slices.IndexFunc(changes, func(has Change) bool { return has.Began.Equal(c.Began) }); at < 0 {
			changes = append(changes, c)
		} else if len(c.Ran) > len(changes[at].Ran) {
			changes[at] = c
		}
	}
	return changes
}

func (c *Change) Tells(reporter string) {
	if !slices.Contains(c.Told, reporter) {
		c.Told = append(c.Told, reporter)
	}
}

const Remembered = 20

func (c *Change) showsIn(t evaluating.Tree) (shows, quiet bool) {
	quiet = true
	for _, r := range c.Ran {
		if t.Has[r.Evaluator] {
			shows, quiet = true, quiet && (!r.Moved || r.Evaluator == t.Top)
		}
	}
	whatChangedIsGone := len(c.Of) > 0 && !slices.ContainsFunc(c.Of, func(piece string) bool { return t.Has[piece] })
	return shows && !whatChangedIsGone, quiet
}

func (c *Change) In(t evaluating.Tree) (part Change) {
	_, quiet := c.showsIn(t)
	part = Change{Began: c.Began, Told: c.Told, Quiet: quiet}
	for _, piece := range c.Of {
		if t.Has[piece] {
			part.Of = append(part.Of, piece)
		}
	}
	ranLater := map[string]bool{}
	for _, r := range slices.Backward(c.Ran) {
		if t.Has[r.Evaluator] && !ranLater[r.Evaluator] {
			ranLater[r.Evaluator] = true
			part.Ran = append(part.Ran, r)
		}
	}
	slices.Reverse(part.Ran)
	return part
}

func Last(t evaluating.Tree, changes []*Change) (last []*Change) {
	changes = slices.SortedStableFunc(slices.Values(changes), func(a, b *Change) int { return a.Began.Compare(b.Began) })
	for _, c := range slices.Backward(changes) {
		if shows, quiet := c.showsIn(t); shows && (len(last) == 0 || !quiet) && len(last) < Remembered {
			last = append(last, c)
		}
	}
	slices.Reverse(last)
	return last
}

type Kept struct {
	each []*Change
	at   time.Time
}

func (k *Kept) All() []*Change {
	if k == nil {
		return nil
	}
	return k.each
}

func (k *Kept) MovedAt() (at time.Time) {
	if k != nil {
		at = k.at
	}
	return at
}

func (k *Kept) Now(each []*Change) Kept {
	return Kept{each, occurrence.Later(time.Now(), k.MovedAt().Add(1))}
}

func (k Kept) Same(as Kept) bool { return k.at.Equal(as.at) }

type UnderWay struct{ each []underWay }

type underWay struct {
	is     *Change
	isOver func() bool
}

func (u underWay) over() bool { return u.isOver() }

func (w *UnderWay) Begins(c *Change, isOver func() bool) {
	w.each = append(w.each, underWay{c, isOver})
}

func (w *UnderWay) AnyOver() bool { return slices.ContainsFunc(w.each, underWay.over) }

func (w *UnderWay) TakesOutWhatsOver() (over []*Change) {
	w.each = slices.DeleteFunc(w.each, func(u underWay) bool {
		if u.over() {
			over = append(over, u.is)
			return true
		}
		return false
	})
	return over
}
