package passing

import (
	"slices"
	"testing"
	"time"
)

func TestChangesJoinedAreInOrderEachOnceWhicheverListHasThem(t *testing.T) {
	var all []*Change
	for i := range 6 {
		all = append(all, &Change{Began: time.Unix(int64(i), 0)})
	}
	of := func(which ...int) (some []*Change) {
		for _, i := range which {
			some = append(some, all[i])
		}
		return some
	}
	for _, c := range []struct{ one, other, want []*Change }{
		{nil, of(1, 2), of(1, 2)},
		{of(1, 2), nil, of(1, 2)},
		{of(0, 1), of(2, 3), of(0, 1, 2, 3)},
		{of(2, 3), of(0, 1), of(0, 1, 2, 3)},
		{of(0, 2, 5), of(1, 2, 3, 4), of(0, 1, 2, 3, 4, 5)},
		{of(0, 1, 2), of(1, 2), of(0, 1, 2)},
	} {
		one, other := slices.Clone(c.one), slices.Clone(c.other)
		if is := Joined(c.one, c.other); !slices.Equal(is, c.want) {
			t.Errorf("%v with %v: %v", c.one, c.other, is)
		}
		if !slices.Equal(c.one, one) || !slices.Equal(c.other, other) {
			t.Error("joining them changed what it was given")
		}
	}
}
