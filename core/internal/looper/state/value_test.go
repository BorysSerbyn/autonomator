package state

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type room struct {
	wanted Value[int]
	warm   struct{ NamedValue[bool] }
	files  Value[inside]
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
	s.Signals = func(context.Context, []string) {}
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
	if err := byTheKitchen(func(Write) error { s.Changed("hall", "the hall's log"); return nil }); !errors.As(err, new(NotItsOwn)) {
		t.Errorf("the kitchen changed the hall's log: %v", err)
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
