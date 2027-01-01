package resting

import (
	"slices"
	"testing"
)

func TestAListMovesWithWhatItRestsOnUntilItsRenewed(t *testing.T) {
	var l Lists[string]
	moves := func(piece string, want ...string) {
		t.Helper()
		if some := l.Changed(slices.Values([]string{piece})); some != (len(want) > 0) || !slices.Equal(slices.Sorted(slices.Values(l.Moved())), slices.Sorted(slices.Values(want))) {
			t.Fatalf("%s moved %q (%v), want %q", piece, l.Moved(), some, want)
		}
	}
	l.RestsOn("read the ping address", []string{"mail: definition", "mail: definition"})
	l.RestsOn("check the folder", []string{"mail: definition", "mail: folder"})
	moves("mail: paused")
	moves("mail: definition", "read the ping address", "check the folder")
	l.RestsOn("check the folder", []string{"mail: folder"})
	moves("mail: definition", "read the ping address")
	l.Forget("read the ping address")
	moves("mail: definition")
	l.RestsOn("check the folder", nil)
	if moves("mail: folder"); len(l.of) > 0 || len(l.on) > 0 {
		t.Fatalf("still kept: %v, %v", l.of, l.on)
	}
}
