package widening

import (
	"slices"
	"testing"
)

func TestAPieceTellsTheStreamsThatCoverItUntilWhoseTheyAreIsGone(t *testing.T) {
	var s Streams[string]
	s.Covers("mail", "what mail may have missed", "mail: place")
	s.Covers("mail", "what mail may have missed", "mail: jobs")
	s.Covers("the app", "how catch-ups went", "mail: place")
	if is := s.Over("mail: place"); !slices.Equal(is, []string{"what mail may have missed", "how catch-ups went"}) {
		t.Fatalf("its place tells %q", is)
	}
	s.Forget(func(by string) bool { return by == "mail" })
	if is := s.Over("mail: place"); !slices.Equal(is, []string{"how catch-ups went"}) {
		t.Fatalf("its place still tells %q", is)
	}
	if is := s.Over("mail: jobs"); len(is) > 0 || len(s.over) != 1 {
		t.Fatalf("its jobs still tell %q", is)
	}
}
