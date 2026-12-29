package passing

import (
	"slices"
	"sync"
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

	noting sync.Mutex
}

type Ran struct {
	Evaluator string
	At        time.Time
	Moved     bool
	Health    runstatus.Health
}

func (c *Change) Through(r Ran) {
	c.noting.Lock()
	defer c.noting.Unlock()
	if at := slices.IndexFunc(c.Ran, func(was Ran) bool { return was.Evaluator == r.Evaluator }); at < 0 {
		c.Ran = append(c.Ran, r)
	} else {
		r.Moved = r.Moved || c.Ran[at].Moved
		c.Ran[at] = r
	}
}

func (c *Change) Tells(reporter string) {
	c.noting.Lock()
	defer c.noting.Unlock()
	if !slices.Contains(c.Told, reporter) {
		c.Told = append(c.Told, reporter)
	}
}

const Remembered = 20

func (c *Change) in(t evaluating.Tree) (part *Change, shows bool) {
	c.noting.Lock()
	defer c.noting.Unlock()
	part = &Change{Began: c.Began, Told: slices.Clone(c.Told), Quiet: true}
	for _, piece := range c.Of {
		if t.Has[piece] {
			part.Of = append(part.Of, piece)
		}
	}
	for _, r := range c.Ran {
		if t.Has[r.Evaluator] {
			part.Ran = append(part.Ran, r)
			part.Quiet = part.Quiet && (!r.Moved || r.Evaluator == t.Top)
		}
	}
	whatChangedIsGone := len(c.Of) > 0 && len(part.Of) == 0
	return part, len(part.Ran) > 0 && !whatChangedIsGone
}

func Within(t evaluating.Tree, changes []*Change) (parts []*Change) {
	for _, c := range changes {
		if part, shows := c.in(t); shows {
			parts = append(parts, part)
		}
	}
	return parts
}

func Last(t evaluating.Tree, changes []*Change) (last, parts []*Change) {
	changes = slices.SortedStableFunc(slices.Values(changes), func(a, b *Change) int { return a.Began.Compare(b.Began) })
	for _, c := range slices.Backward(changes) {
		if part, shows := c.in(t); shows && (len(last) == 0 || !part.Quiet) && len(last) < Remembered {
			last, parts = append(last, c), append(parts, part)
		}
	}
	slices.Reverse(last)
	slices.Reverse(parts)
	return last, parts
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
