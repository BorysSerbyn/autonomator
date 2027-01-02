package state

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
)

type room struct {
	wanted Value[int]
	warm   struct{ NamedValue[bool] }
	files  Value[inside]
	notes  Stored[[]string, *[]string]
}

type inside map[string]int

func (is inside) PartsSince(was inside) (parts []string) {
	for name := range is {
		if is[name] != was[name] {
			parts = append(parts, "the "+name)
		}
	}
	return parts
}

func rooms(s *State) (kitchen, hall *room) {
	kitchen, hall = &room{}, &room{}
	kitchen.wanted.Store(Write{}, new(18))
	s.Keeps(kitchen, "kitchen", "")
	s.Keeps(hall, "hall", "")
	return kitchen, hall
}

func TestAValueSaysItselfThatItChanged(t *testing.T) {
	s := New()
	var moved []string
	s.Signals = func(_ context.Context, streams []string) { moved = streams }
	kitchen, _ := rooms(s)
	for _, c := range []struct {
		change func(w Write) error
		want   []string
	}{
		{func(w Write) error { return kitchen.wanted.Holds(w, 18) }, nil},
		{func(w Write) error { return kitchen.wanted.Holds(w, 20) }, []string{"kitchen: wanted", "kitchen"}},
		{func(w Write) error { return kitchen.warm.Holds(w, true) }, []string{"kitchen: warm"}},
		{func(w Write) error { return kitchen.files.Holds(w, inside{"door": 1}) }, []string{"kitchen: files", "kitchen", "kitchen: the door"}},
	} {
		moved = nil
		if err := s.Write(t.Context(), c.change); err != nil || !slices.Equal(moved, c.want) {
			t.Errorf("it said %q moved, want %q: %v", moved, c.want, err)
		}
	}
}

func TestAWriteByAThingReachesOnlyItsOwn(t *testing.T) {
	s := New()
	var moved []string
	s.Signals = func(_ context.Context, each []string) { moved = append(moved, each...) }
	kitchen, hall := rooms(s)
	byTheKitchen := func(change func(w Write) error) error {
		return s.Write(t.Context(), func(w Write) error {
			return w.By("kitchen", func() error { return w.By("hall", func() error { return change(w) }) })
		})
	}
	if err := byTheKitchen(func(w Write) error { return kitchen.wanted.Holds(w, 21) }); err != nil || *kitchen.wanted.Load() != 21 {
		t.Errorf("its own: %v, %v", kitchen.wanted.Load(), err)
	}
	if err := byTheKitchen(func(w Write) error { return hall.wanted.Holds(w, 21) }); !errors.As(err, new(NotItsOwn)) || hall.wanted.Load() != nil {
		t.Errorf("the kitchen changed the hall's: %v, %v", hall.wanted.Load(), err)
	}
	notes := 0
	noting := func(of *room) error {
		return byTheKitchen(func(w Write) error { return of.notes.Change(w, func(*[]string) error { notes++; return nil }) })
	}
	if err := noting(kitchen); err != nil || notes != 1 {
		t.Errorf("its own notes: %v", err)
	}
	if err := noting(hall); !errors.As(err, new(NotItsOwn)) || notes != 1 {
		t.Errorf("the kitchen changed the hall's notes: %v", err)
	}
	moved = nil
	if err := byTheKitchen(func(w Write) error {
		_ = kitchen.wanted.Holds(w, 30)
		hall.wanted.Store(w, new(30))
		return kitchen.notes.Change(w, func(*[]string) error { notes++; return nil })
	}); !errors.As(err, new(NotItsOwn)) || *kitchen.wanted.Load() != 21 || notes != 1 || len(moved) > 0 {
		t.Errorf("it overstepped, and its own changed still: %v, %d notes, %q moved: %v", *kitchen.wanted.Load(), notes, moved, err)
	}
	if err := New().Write(t.Context(), func(w Write) error { return hall.wanted.Holds(w, 22) }); err == nil || hall.wanted.Load() != nil {
		t.Errorf("another app's write changed it: %v, %v", hall.wanted.Load(), err)
	}
}

func TestAWriteIsOverOnceItsIn(t *testing.T) {
	s := New()
	s.Signals = func(context.Context, []string) {}
	kitchen, _ := rooms(s)
	var was Write
	if err := s.Write(t.Context(), func(w Write) error { was = w; return nil }); err != nil {
		t.Fatal(err)
	}
	for name, w := range map[string]Write{"one that's over": was, "one made up": {}} {
		func() {
			defer func() {
				if recover() == nil || *kitchen.wanted.Load() != 18 {
					t.Errorf("%s still changed it to %d", name, *kitchen.wanted.Load())
				}
			}()
			kitchen.wanted.Store(w, new(30))
		}()
	}
}

func TestWhatsToldTwiceIsTwoEventsUnlessItSaysWhichItIs(t *testing.T) {
	s := New()
	var came []string
	s.HandsOn = func(evs []sequencer.Event) {
		for _, ev := range evs {
			came = append(came, ev.ID)
		}
	}
	for range 2 {
		if err := s.Write(t.Context(), func(w Write) error {
			w.Tells(sequencer.Event{Stream: "doorbell", Says: "rang"}, sequencer.Event{Stream: "post", ID: "a letter"})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(came) != 4 || came[0] == "" || came[0] == came[2] || came[1] != "a letter" || came[3] != "a letter" {
		t.Errorf("what came is called %q", came)
	}
}
