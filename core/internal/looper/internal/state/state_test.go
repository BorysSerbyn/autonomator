package state

import (
	"context"
	"slices"
	"testing"
	"time"
)

func fresh(t *testing.T) (s *State, writes func(moved ...string) (signals []string)) {
	s = New()
	var signals []string
	s.Signals = func(_ context.Context, streams []string) { signals = append(signals, streams...) }
	return s, func(moved ...string) []string {
		t.Helper()
		signals = nil
		if err := s.Write(t.Context(), func(Write) error { s.Moved(moved...); return nil }); err != nil {
			t.Fatal(err)
		}
		return signals
	}
}

func TestAStreamPassesOnWhatItListensToOnceAWriteAndNeverInACircle(t *testing.T) {
	s, writes := fresh(t)
	passes := func(by, to string, from ...string) { s.Listens(by, func() { s.Moved(to) }, from...) }
	passes("mail", "what mail may have missed", "mail: place", "mail: jobs")
	passes("the app", "what any may have missed", "what mail may have missed")
	passes("the app", "mail: jobs", "what any may have missed")
	all := []string{"mail: place", "what mail may have missed", "what any may have missed", "mail: jobs"}
	if got := writes("mail: place"); !slices.Equal(got, all) {
		t.Fatalf("its place signals %q", got)
	}
	s.NoMoreOf(func(by any) bool { return by == "mail" })
	if got := writes("mail: place"); !slices.Equal(got, all[:1]) {
		t.Fatalf("with no one listening any more, its place signals %q", got)
	}
	if s.NoMoreOf(func(by any) bool { return by == "the app" }); len(s.heardBy) > 0 || len(s.each) > 0 {
		t.Fatalf("still kept: %v, %v", s.heardBy, s.each)
	}
}

func TestOnlyWhoRestsOnAPipeHearsWhatItPutsOut(t *testing.T) {
	s, writes := fresh(t)
	heard := 0
	s.Listens("a list", func() { heard++; s.Moved("whose lists moved") }, "core: status")
	writes()
	for _, pipe := range []string{"core: verdict", "core: status"} {
		s.Between(func() { s.PassesOn(t.Context(), pipe) })
	}
	if got := writes("another"); heard != 1 || !slices.Equal(got, []string{"another"}) {
		t.Fatalf("heard %d times, and the next write signals %q", heard, got)
	}
}

func TestAWriteThatWaitsGoesBeforeTheNextLookBetweenWrites(t *testing.T) {
	s, _ := fresh(t)
	is := ""
	for range 100 {
		is = "before"
		written := make(chan error, 1)
		s.Between(func() {
			go func() { written <- s.Write(context.Background(), func(Write) error { is = "meanwhile"; return nil }) }()
			for s.waiting.Load() == 0 {
				time.Sleep(time.Microsecond)
			}
		})
		s.Between(func() {
			if is != "meanwhile" {
				t.Errorf("it saw what was there %s", is)
			}
		})
		if err := <-written; err != nil {
			t.Fatal(err)
		}
	}
}
