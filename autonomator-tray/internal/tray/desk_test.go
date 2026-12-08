package tray

import (
	"sync"
	"testing"
	"time"
)

// slowNotes shows each note slowly (as a toast's PowerShell does), letting
// the test act while it's being shown.
type slowNotes struct {
	mu      sync.Mutex
	next    uint32
	showing chan uint32 // each note's ID, as it starts showing
	shown   chan struct{}
}

func (s *slowNotes) Notify(Note) (uint32, error) {
	s.mu.Lock()
	s.next++
	id := s.next
	s.mu.Unlock()
	s.showing <- id
	<-s.shown
	return id, nil
}

func (s *slowNotes) CanAsk() bool { return true }

// Showing a note doesn't hold up actions on others, and an action on a note
// still being shown reaches its handler once it's posted.
func TestDeskDoesntWaitOnNotify(t *testing.T) {
	n := &slowNotes{showing: make(chan uint32), shown: make(chan struct{})}
	d := NewDesk(n)
	got := make(chan string, 2)
	post := func() {
		go func() { _ = d.Post(Note{}, func(a string) { got <- a }) }()
	}

	post()
	id := <-n.showing
	n.shown <- struct{}{}
	post()
	second := <-n.showing
	// The first is posted; the second still showing: acting on the first
	// isn't held up, and an action on the second waits for its handler.
	done := make(chan struct{})
	go func() {
		d.Invoked(id, "first")
		d.Invoked(second, "early")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Invoked waited for a note being shown")
	}
	if a := <-got; a != "first" {
		t.Fatalf("got %q", a)
	}
	n.shown <- struct{}{}
	select {
	case a := <-got:
		if a != "early" {
			t.Fatalf("got %q", a)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an action on a note being shown was lost")
	}

	d.Closed(id)
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.handlers[id]; ok || len(d.early) != 0 {
		t.Errorf("handlers %v, early %v", d.handlers, d.early)
	}
}
