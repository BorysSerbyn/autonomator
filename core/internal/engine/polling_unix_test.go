//go:build unix

package engine

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestASlowPollHoldsNothingUpAndEndsOnceNothingAsksForIt(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ntimeout: 1h\n", "sleep 1000\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "true\n")
	p := pipelineOf(t, a)
	looksByTheClock(t, loaded(a))
	polls := func() bool { return p.a.graph.inside().Busy("poll stream cal") }
	for range 2 {
		waitUntil(t, "a poll", polls)
		began := time.Now()
		setEnabled(t, a, "open-meet", false)
		waitUntil(t, "no poll", func() bool { return !polls() })
		setEnabled(t, a, "open-meet", true)
		if took := time.Since(began); took > 10*time.Second {
			t.Fatalf("it took %s to turn what listens off and on", took)
		}
	}
	if f := failureOf(a, "cal"); f != nil {
		t.Fatalf("it fails of %+v", f)
	}
}

func TestAStreamIsPolledOnceItsIntervalIsOver(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 10m\n", "echo polled >> polls\nfalse\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "true\n")
	p := pipelineOf(t, a)
	s, tick := a.graph.at(Streams, "cal").(*Stream), ticksOn(t, p)
	at := time.Now()
	after := func(since time.Duration, want int) {
		t.Helper()
		sets(a.graph, func(w looper.Write) { s.read.Store(w, &streams.StreamState{TriedAt: time.Now().Add(-since)}) })
		tick(at)
		at = at.Add(occurrence.TickEvery)
		p.a.graph.Going.Wait()
		if got := strings.Count(mustRead(t, filepath.Join(a.Layout.StreamData("cal"), "polls")), "polled"); got != want {
			t.Fatalf("%s after the last, polled %d times, not %d", since, got, want)
		}
	}
	after(time.Hour, 1)
	after(9*time.Minute, 1)
	after(11*time.Minute, 2)
	after(time.Minute, 2)
}
