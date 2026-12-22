package memory

import (
	"slices"
	"testing"
)

func TestAListIsWhatIAskedToRemember(t *testing.T) {
	l, err := List(nil).With("  Weeks start\n on Monday ")
	if err != nil || !slices.Equal(l, List{"Weeks start on Monday"}) {
		t.Fatal(l, err)
	}
	for _, bad := range []string{" ", "Weeks start on Monday"} {
		if _, err := l.With(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	l, _ = l.With("Use the staging API")
	if _, err := l.Changed(1, "Weeks start on Monday"); err == nil {
		t.Error("changed into another one it has")
	}
	was := slices.Clone(l)
	now, err := l.Changed(1, "Use the live API")
	if err != nil || !slices.Equal(now.Without(0), List{"Use the live API"}) || !slices.Equal(l, was) {
		t.Errorf("%v from %v: %v", now, l, err)
	}
	if got := now.Render(); got != "Things I've asked you to remember:\n- Weeks start on Monday\n- Use the live API\n" {
		t.Errorf("a run is given %q", got)
	}
	if got := Cleaned([]string{"one", "one", "", " two "}); !slices.Equal(got, List{"one", "two"}) {
		t.Errorf("cleaned: %v", got)
	}
}
