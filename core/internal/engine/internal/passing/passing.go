package passing

import (
	"slices"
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
}

type Ran struct {
	Evaluator string
	At        time.Time
	Moved     bool
	Health    runstatus.Health
}

type OnTheirWay struct{ each []*Change }

func (o *OnTheirWay) Enter(pieces []string, allThrough bool) {
	if len(o.each) == 0 || allThrough {
		o.each = append(o.each, &Change{Began: time.Now()})
	}
	is := o.each[len(o.each)-1]
	for _, piece := range pieces {
		if !slices.Contains(is.Of, piece) {
			is.Of = append(is.Of, piece)
		}
	}
}

func (o *OnTheirWay) Through(r Ran) {
	if len(o.each) == 0 {
		return
	}
	is := o.each[len(o.each)-1]
	if at := slices.IndexFunc(is.Ran, func(was Ran) bool { return was.Evaluator == r.Evaluator }); at < 0 {
		is.Ran = append(is.Ran, r)
	} else {
		r.Moved = r.Moved || is.Ran[at].Moved
		is.Ran[at] = r
	}
}

func (o *OnTheirWay) Reached(reporter string, at time.Time) {
	for _, c := range slices.Backward(o.each) {
		if !c.Began.After(at) {
			if !slices.Contains(c.Told, reporter) {
				c.Told = append(c.Told, reporter)
			}
			return
		}
	}
}

func (o *OnTheirWay) Leave(allThrough bool) []*Change {
	through := len(o.each)
	if through > 0 && !allThrough {
		through--
	}
	left := o.each[:through]
	o.each = slices.Clone(o.each[through:])
	return left
}

const Remembered = 20

func (c *Change) in(t evaluating.Tree) *Change {
	part := &Change{Began: c.Began, Told: c.Told, Quiet: true}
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

func Last(were, through []*Change) (last []*Change) {
	for _, c := range slices.Concat(were, through) {
		if newest := len(last) - 1; newest >= 0 && last[newest].Quiet {
			last = last[:newest]
		}
		last = append(last, c)
	}
	return slices.Clone(last[max(0, len(last)-Remembered):])
}
