package dispatch

import (
	"context"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func redUntil(red *atomic.Bool, jobs ...Job) []Job {
	for _, j := range jobs {
		j.Work.(*work).isRed = red
	}
	return jobs
}

func TestWhatCantBeginStaysUntilItsToldToGoOnAndIsntBusy(t *testing.T) {
	r, red := newRecorder(), &atomic.Bool{}
	red.Store(true)
	r.takes(redUntil(red, job("a", "a1", beside), job("a", "a2", beside))...)
	r.d.Going.Wait()
	if !r.d.HoldsUp("a") || r.d.Busy("a") || len(r.d.Whys("a")) != 2 {
		t.Fatalf("held up: %t, busy: %t, waiting: %d", r.d.HoldsUp("a"), r.d.Busy("a"), len(r.d.Whys("a")))
	}
	r.takes(job("a", "by hand", beside))
	r.d.Going.Wait()
	red.Store(false)
	r.mu.Lock()
	r.ran = nil
	r.mu.Unlock()
	for range 3 {
		r.d.GoesOn(context.Background(), "a")
		r.d.Going.Wait()
	}
	if ran, dropped := r.got(); !slices.Equal(ran, []string{"a1", "a2"}) || len(dropped) != 0 || r.d.HoldsUp("a") {
		t.Fatalf("ran %v, dropped %v", ran, dropped)
	}
}

func TestTheOldestGivesWayOnceTooManyAreHeldUp(t *testing.T) {
	r, red := newRecorder(), &atomic.Bool{}
	red.Store(true)
	for i := range MaxHeldUp + 2 {
		r.takes(redUntil(red, job("a", strconv.Itoa(i), beside))...)
		r.d.Going.Wait()
	}
	if _, dropped := r.got(); !slices.Equal(dropped, []string{"0", "1"}) || len(r.d.Whys("a")) != MaxHeldUp {
		t.Fatalf("dropped %v, and %d wait", dropped, len(r.d.Whys("a")))
	}
	if dropped := r.d.Drop(context.Background(), "a", context.Canceled); dropped != MaxHeldUp || r.d.HoldsUp("a") {
		t.Fatalf("%d dropped as it's stopped", dropped)
	}
}

func TestABatchThatWaitsIsOneJobForAllItsEvents(t *testing.T) {
	batch := Way{StaleAfter: time.Hour, InBatches: true}
	for _, heldUp := range []bool{false, true} {
		r, red := newRecorder(), &atomic.Bool{}
		red.Store(heldUp)
		first := r.gate("first")
		r.takes(redUntil(red, job("a", "first", batch))...)
		r.takes(redUntil(red, job("a", "second", batch))...)
		r.takes(redUntil(red, job("a", "third", batch))...)
		close(first)
		r.d.Going.Wait()
		want := []string{"first", "second+third"}
		if heldUp {
			red.Store(false)
			r.mu.Lock()
			r.ran = nil
			r.mu.Unlock()
			if waits := len(r.d.Whys("a")); waits != 1 {
				t.Fatalf("%d wait", waits)
			}
			r.d.GoesOn(context.Background(), "a")
			r.d.Going.Wait()
			want = []string{"first+second+third"}
		}
		if ran, _ := r.got(); !slices.Equal(ran, want) {
			t.Fatalf("held up: %t, ran %v, want %v", heldUp, ran, want)
		}
	}
}

func TestWhatItAlreadyHasIsntTakenAgain(t *testing.T) {
	for what, way := range map[string]Way{"one at a time": beside, "in batches": {StaleAfter: time.Hour, InBatches: true}} {
		for _, heldUp := range []bool{false, true} {
			r, red := newRecorder(), &atomic.Bool{}
			red.Store(heldUp)
			first := r.gate("first")
			for range 2 {
				r.takes(redUntil(red, job("a", "first", way), job("a", "second", way))...)
			}
			if heldUp {
				close(first)
				r.d.Going.Wait()
			}
			waits := 0
			for _, why := range r.d.Whys("a") {
				waits += why.Len()
			}
			if waits != 2 {
				t.Errorf("%s, held up: %t: it has %d", what, heldUp, waits)
			}
			if !heldUp {
				close(first)
				r.d.Going.Wait()
				if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "second"}) {
					t.Errorf("%s: ran %v", what, ran)
				}
			}
		}
	}
}
