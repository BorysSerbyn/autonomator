package engine

import (
	"context"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
)

func TestRunsWaitForTheNetworkAfterAWake(t *testing.T) {
	a := testApp(t)
	waited := 0
	waits := func() { waited++ }
	if began := time.Now(); !a.untilSettled(context.Background(), "r", waits) || waited > 0 || time.Since(began) > time.Second {
		t.Fatal("held a run with no wake heard")
	}
	at := time.Now().Add(-WakeSettle + 300*time.Millisecond)
	woken, err := readWakes(context.Background(), a, sequencer.Fired{Events: watchingForWakes.Saying(woke{at, time.Hour})})
	if err != nil || a.graph.writer.apply(&changeOf[*clockStream]{a.graph.clock(), woken}) != nil {
		t.Fatalf("hearing the wake: %v", err)
	}
	a.untilSettled(context.Background(), "r", waits)
	if since := time.Since(at); since < WakeSettle || waited != 1 {
		t.Fatalf("a run started %s after the wake, and said %d times that it waits", since, waited)
	}
}
