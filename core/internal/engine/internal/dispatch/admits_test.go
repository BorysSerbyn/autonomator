package dispatch

import (
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func TestOnlyAnAdmittedJobRunsAndForWhatItWasAdmittedFor(t *testing.T) {
	r := newRecorder()
	r.admits = func(j Job) (occurrence.Actual, bool) {
		return job(j.Of(), "fresh", beside).Why, j.Of() != "paused"
	}
	r.takes(job("paused", "p1", beside), job("brief", "b1", beside))
	r.d.Going.Wait()
	if ran, _ := r.got(); len(ran) != 1 || ran[0] != "fresh" {
		t.Fatalf("ran %q", ran)
	}
}

func TestAJobAskedForAgainWhileItsTurnedAwayGetsAnotherTurn(t *testing.T) {
	r, turns := newRecorder(), 0
	brief := job("brief", "b1", beside)
	r.admits = func(j Job) (occurrence.Actual, bool) {
		if turns++; turns == 1 {
			r.takes(brief)
		}
		return j.Why, turns > 1
	}
	r.takes(brief)
	r.d.Going.Wait()
	if ran, _ := r.got(); turns != 2 || len(ran) != 1 {
		t.Fatalf("%d turns, ran %q", turns, ran)
	}
}
