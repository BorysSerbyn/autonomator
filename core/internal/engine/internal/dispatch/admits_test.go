package dispatch

import (
	"context"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func TestOnlyAnAdmittedJobRunsAndForWhatItWasAdmittedFor(t *testing.T) {
	r := newRecorder()
	r.d.Admits = func(_ context.Context, j Job) (occurrence.Actual, bool) {
		return job(j.Hook(), "fresh", beside).Why, j.Hook() != "paused"
	}
	if err := r.d.Awaiting(job("paused", "p1", beside), job("brief", "b1", beside))(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ran, _ := r.got(); len(ran) != 1 || ran[0] != "fresh" {
		t.Fatalf("ran %q", ran)
	}
}
