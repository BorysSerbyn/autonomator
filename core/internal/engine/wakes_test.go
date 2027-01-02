package engine

import (
	"context"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

func TestRunsWaitForTheNetworkAfterAWake(t *testing.T) {
	a := testApp(t)
	if began := time.Now(); !a.untilSettled(context.Background(), "r") || time.Since(began) > time.Second {
		t.Fatal("held a run with no wake heard")
	}
	at := time.Now().Add(-WakeSettle + 300*time.Millisecond)
	woken, err := readWakes(context.Background(), looper.Fired{Events: watchingForWakes.Saying(woke{at, time.Hour})})
	if err != nil || a.graph.apply(&changeOf[*clockStream]{a.graph.clock(), woken}) != nil {
		t.Fatalf("hearing the wake: %v", err)
	}
	a.untilSettled(context.Background(), "r")
	if since := time.Since(at); since < WakeSettle {
		t.Fatalf("a run started %s after the wake", since)
	}
}
