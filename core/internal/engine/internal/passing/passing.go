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
}

type Ran struct {
	Evaluator   string
	At          time.Time
	Moved       bool
	Was, Health runstatus.Health
}

type because struct{}

func Because(ctx context.Context, of []*Change) context.Context {
	if len(of) == 0 {
		return ctx
	}
	first := of[0].Began
	for _, c := range of[1:] {
		first = occurrence.Earlier(first, c.Began)
	}
	return context.WithValue(ctx, because{}, first)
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

const Remembered = 20

func (c *Change) Reaches(end string) bool {
	return slices.ContainsFunc(c.Ran, func(r Ran) bool { return r.Moved && r.Evaluator == end })
}

func Last(ends []string, changes []*Change) (last []*Change) {
	changes = slices.SortedStableFunc(slices.Values(changes), began)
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

func Joined(one, other []*Change) []*Change {
	switch {
	case len(one) == 0:
		return slices.Clip(other)
	case len(other) == 0 || began(one[len(one)-1], other[0]) < 0:
		return append(one, other...)
	}
	var more []*Change
	for _, c := range other {
		if _, has := slices.BinarySearchFunc(one, c, began); !has {
			more = append(more, c)
		}
	}
	if len(more) == 0 {
		return one
	}
	all := make([]*Change, 0, len(one)+len(more))
	for _, c := range more {
		before, _ := slices.BinarySearchFunc(one, c, began)
		all = append(append(all, one[:before]...), c)
		one = one[before:]
	}
	return append(all, one...)
}

func began(a, b *Change) int { return a.Began.Compare(b.Began) }
