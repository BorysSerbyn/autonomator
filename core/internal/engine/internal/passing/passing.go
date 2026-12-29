package passing

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Change struct {
	Began   time.Time
	Because time.Time
	Of      []string
	Ran     []Ran
	Told    []string
}

type Ran struct {
	Evaluator   string
	At          time.Time
	Moved       bool
	Was, Health runstatus.Health
}

type because struct{}

func Because(ctx context.Context, of []*Change) context.Context {
	var latest time.Time
	for _, c := range of {
		latest = occurrence.Later(latest, c.Began)
	}
	return context.WithValue(ctx, because{}, latest)
}

func WhatCaused(ctx context.Context) time.Time {
	at, _ := ctx.Value(because{}).(time.Time)
	return at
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

func (c *Change) Reaches(end string) bool {
	return slices.ContainsFunc(c.Ran, func(r Ran) bool { return r.Moved && r.Evaluator == end })
}

func Last(ends []string, changes []*Change) (last []*Change) {
	changes = slices.SortedStableFunc(slices.Values(changes), func(a, b *Change) int { return a.Began.Compare(b.Began) })
	reached := map[string]bool{}
	for _, c := range slices.Backward(changes) {
		quiet, lastThere := true, false
		for _, end := range ends {
			if c.Reaches(end) {
				quiet, lastThere, reached[end] = false, lastThere || !reached[end], true
			}
		}
		if lastThere || len(last) == 0 || !quiet && len(last) < Remembered {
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
