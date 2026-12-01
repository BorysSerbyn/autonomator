package winproc

import (
	"reflect"
	"sort"
	"testing"
)

func TestChildren(t *testing.T) {
	got := children(map[uint32]uint32{0: 0, 4: 0, 10: 4, 11: 4, 12: 10})
	for _, c := range got {
		sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
	}
	want := map[uint32][]uint32{0: {4}, 4: {10, 11}, 10: {12}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

// What ends a tree never ends the process doing it, nor what started it:
// the installer stopping the scheduler may be the scheduler's own update.
func TestLineage(t *testing.T) {
	parents := map[uint32]uint32{0: 0, 4: 0, 10: 4, 12: 10, 20: 12}
	if got, want := lineage(parents, 20), map[uint32]bool{20: true, 12: true, 10: true, 4: true, 0: true}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
	// IDs reused into a loop: it ends.
	if got := lineage(map[uint32]uint32{1: 2, 2: 1}, 1); len(got) != 2 {
		t.Errorf("%v", got)
	}
	if got := lineage(nil, 7); !reflect.DeepEqual(got, map[uint32]bool{7: true}) {
		t.Errorf("%v", got)
	}
}
