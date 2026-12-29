package followedlayout

import (
	"cmp"
	"math"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
)

const rowsBeyondAny = math.MaxInt

func (l *layout) picked(list []*Thing, slots int, which, open string) (ones, rest []*Thing) {
	if l.opened.has(allOf+which) || len(list) <= slots {
		return list, nil
	}
	of, moved, lately := map[string]bool{}, map[string]bool{}, []string{}
	if l.shown != nil {
		for _, p := range l.shown.Of {
			of[rowOf(p)] = true
		}
		for _, t := range list {
			moved[t.Key] = l.shown.worksOut(t.its(engine.TheStatus))
		}
	}
	for _, c := range l.Changes {
		for _, p := range c.Of {
			lately = append(lately, rowOf(p))
		}
	}
	place := func(t *Thing) int {
		last := slices.Index(lately, t.Key)
		switch {
		case t.Key == open:
			return 0
		case of[t.Key]:
			return 1
		case moved[t.Key]:
			return 2
		case t.health() == "error":
			return 3
		case t.health() == "attention":
			return 4
		case last >= 0:
			return 5 + last
		}
		return rowsBeyondAny
	}
	first := slices.SortedStableFunc(slices.Values(list), func(a, b *Thing) int { return cmp.Compare(place(a), place(b)) })
	first = first[:max(1, slots-1)]
	for _, t := range list {
		if slices.Contains(first, t) {
			ones = append(ones, t)
		} else {
			rest = append(rest, t)
		}
	}
	return ones, rest
}

func shared(slots, a, b int) (int, int) {
	if a+b <= slots {
		return a, b
	}
	few := min(b, max(2, int(math.Round(float64(slots)*.25)), slots-a))
	return max(2, slots-few), few
}

func needing(list []*Thing) (n int) {
	for _, t := range list {
		if isBad(t.health()) {
			n++
		}
	}
	return n
}

func theRestSays(rest []*Thing) string {
	if n := needing(rest); n > 0 {
		return needMe(n)
	}
	return "all good"
}
