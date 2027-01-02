package dispatcher

import (
	"context"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func redUntil(red *atomic.Bool, jobs ...given) []given {
	for _, j := range jobs {
		j.work.isRed = red
	}
	return jobs
}

func TestWhatCantBeginStaysUntilItsToldToGoOnAndIsntBusy(t *testing.T) {
	r, red := newRecorder(), &atomic.Bool{}
	red.Store(true)
	r.takes(redUntil(red, jobOf("a", "a1", beside), jobOf("a", "a2", beside))...)
	r.q.dispatcher.Going.Wait()
	if r.q.GoesOn("a").IsNone() || r.q.Busy("a") || len(r.q.JobsOf("a")) != 2 {
		t.Fatalf("held up: %t, busy: %t, waiting: %d", !r.q.GoesOn("a").IsNone(), r.q.Busy("a"), len(r.q.JobsOf("a")))
	}
	r.takes(jobOf("a", "by hand", beside))
	r.q.dispatcher.Going.Wait()
	red.Store(false)
	r.mu.Lock()
	r.ran = nil
	r.mu.Unlock()
	for range 3 {
		_ = r.q.dispatcher.Takes(context.Background(), r.q.GoesOn("a"))
		r.q.dispatcher.Going.Wait()
	}
	if ran, dropped := r.got(); !slices.Equal(ran, []string{"a1", "a2"}) || len(dropped) != 0 || !r.q.GoesOn("a").IsNone() {
		t.Fatalf("ran %v, dropped %v", ran, dropped)
	}
}

func TestTheOldestGivesWayOnceTooManyAreHeldUp(t *testing.T) {
	r, red := newRecorder(), &atomic.Bool{}
	red.Store(true)
	for i := range mostHeldUp + 2 {
		r.takes(redUntil(red, jobOf("a", strconv.Itoa(i), beside))...)
		r.q.dispatcher.Going.Wait()
	}
	if _, dropped := r.got(); !slices.Equal(dropped, []string{"0", "1"}) || len(r.q.JobsOf("a")) != mostHeldUp {
		t.Fatalf("dropped %v, and %d wait", dropped, len(r.q.JobsOf("a")))
	}
	if dropped := r.q.Drop(context.Background(), "a", context.Canceled); dropped != mostHeldUp || !r.q.GoesOn("a").IsNone() {
		t.Fatalf("%d dropped as it's stopped", dropped)
	}
}

func TestABatchThatWaitsIsOneJobForAllItsEvents(t *testing.T) {
	batch := Way{StaleAfter: time.Hour, InBatches: true}
	for _, heldUp := range []bool{false, true} {
		r, red := newRecorder(), &atomic.Bool{}
		red.Store(heldUp)
		first := r.gate("first")
		r.takes(redUntil(red, jobOf("a", "first", batch))...)
		r.takes(redUntil(red, jobOf("a", "second", batch))...)
		r.takes(redUntil(red, jobOf("a", "third", batch))...)
		close(first)
		r.q.dispatcher.Going.Wait()
		want := []string{"first", "second+third"}
		if heldUp {
			red.Store(false)
			r.mu.Lock()
			r.ran = nil
			r.mu.Unlock()
			if waits := len(r.q.JobsOf("a")); waits != 1 {
				t.Fatalf("%d wait", waits)
			}
			_ = r.q.dispatcher.Takes(context.Background(), r.q.GoesOn("a"))
			r.q.dispatcher.Going.Wait()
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
				r.takes(redUntil(red, jobOf("a", "first", way), jobOf("a", "second", way))...)
			}
			if heldUp {
				close(first)
				r.q.dispatcher.Going.Wait()
			}
			waits := 0
			for _, j := range r.q.JobsOf("a") {
				waits += len(j.Why)
			}
			if waits != 2 {
				t.Errorf("%s, held up: %t: it has %d", what, heldUp, waits)
			}
			if !heldUp {
				close(first)
				r.q.dispatcher.Going.Wait()
				if ran, _ := r.got(); !slices.Equal(ran, []string{"first", "second"}) {
					t.Errorf("%s: ran %v", what, ran)
				}
			}
		}
	}
}
