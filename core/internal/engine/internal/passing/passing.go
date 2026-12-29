package passing

import (
	"slices"
	"time"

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

func (o *OnTheirWay) Leave(allThrough bool, watch string) []*Change {
	through := len(o.each)
	if through > 0 && !allThrough {
		through--
	}
	left := o.each[:through]
	o.each = slices.Clone(o.each[through:])
	for _, c := range left {
		c.Quiet = !slices.ContainsFunc(c.Ran, func(r Ran) bool { return r.Moved && r.Evaluator != watch })
	}
	return left
}

const Remembered = 20

func Last(were, through []*Change) []*Change {
	last := slices.Clone(were)
	for _, c := range through {
		if newest := len(last) - 1; newest >= 0 && last[newest].Quiet {
			last = last[:newest]
		}
		last = append(last, c)
	}
	return slices.Clone(last[max(0, len(last)-Remembered):])
}
