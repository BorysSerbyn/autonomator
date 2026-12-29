package passing

import (
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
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

func (c *Change) in(t evaluating.Tree) *Change {
	c.noting.Lock()
	defer c.noting.Unlock()
	part := &Change{Began: c.Began, Told: slices.Clone(c.Told), Quiet: true}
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
	return part
}

func Within(t evaluating.Tree, changes []*Change) (parts []*Change) {
	for _, c := range changes {
		part := c.in(t)
		if whatChangedIsGone := len(c.Of) > 0 && len(part.Of) == 0; len(part.Ran) > 0 && !whatChangedIsGone {
			parts = append(parts, part)
		}
	}
	return parts
}

func Last(were, through []*Change) []*Change {
	last := slices.Concat(were, through)
	slices.SortStableFunc(last, func(a, b *Change) int { return a.Began.Compare(b.Began) })
	newest := len(last) - 1
	last = slices.DeleteFunc(last, func(c *Change) bool { return c.Quiet && c != last[newest] })
	return slices.Clone(last[max(0, len(last)-Remembered):])
}

func Told(kept []*Change, c *Change, by string) []*Change {
	at := slices.IndexFunc(kept, func(k *Change) bool { return k.Began.Equal(c.Began) })
	if at < 0 {
		return kept
	}
	is := kept[at]
	told := &Change{Began: is.Began, Of: is.Of, Ran: is.Ran, Told: slices.Clone(is.Told), Quiet: is.Quiet}
	told.Tells(by)
	kept = slices.Clone(kept)
	kept[at] = told
	return kept
}
