package resting

import (
	"maps"
	"slices"
	"testing"
)

func TestAListMovesWithWhatItRestsOnUntilItsRenewed(t *testing.T) {
	var l Lists[string]
	moves := func(piece string, want ...string) {
		t.Helper()
		if some := l.Changed(slices.Values([]string{piece})); some != (len(want) > 0) || !slices.Equal(slices.Sorted(maps.Keys(l.moved)), slices.Sorted(slices.Values(want))) {
			t.Fatalf("%s moved %v (%v), want %q", piece, l.moved, some, want)
		}
	}
	l.RestsOn("read the ping address", []string{"mail: definition", "mail: definition"})
	l.RestsOn("check the folder", []string{"mail: definition", "mail: folder"})
	moves("mail: paused")
	moves("mail: definition", "read the ping address", "check the folder")
	l.RestsOn("check the folder", []string{"mail: folder"})
	moves("mail: definition", "read the ping address")
	l.Forget(func(list string) bool { return list == "read the ping address" })
	moves("mail: definition")
	l.RestsOn("check the folder", nil)
	if moves("mail: folder"); len(l.of) > 0 || len(l.on) > 0 {
		t.Fatalf("still kept: %v, %v", l.of, l.on)
	}
}

func TestAListThatMovesWhileItsWorkedOutIsToBeRenewedAgain(t *testing.T) {
	for piece, again := range map[string]bool{"mail: folder": true, "mail: paused": false} {
		var l Lists[string]
		l.RestsOn("check the folder", []string{"mail: definition"})
		l.Changed(slices.Values([]string{"mail: definition"}))
		if moved := l.Renews(); !slices.Equal(moved, []string{"check the folder"}) {
			t.Fatalf("moved %q", moved)
		}
		l.Changed(slices.Values([]string{piece}))
		l.RestsOn("check the folder", []string{"mail: folder"})
		if is := l.Renewed(); is != again || l.HasMoved("check the folder") != again {
			t.Errorf("%s changed meanwhile, and it's to be renewed again: %v", piece, is)
		}
	}
}
