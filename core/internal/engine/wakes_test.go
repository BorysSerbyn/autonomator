package engine

import (
	"context"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func TestRunsWaitForTheNetworkAfterAWake(t *testing.T) {
	a := testApp(t)
	waited := 0
	waits := func() { waited++ }
	if began := time.Now(); !a.untilSettled(context.Background(), "r", waits) || waited > 0 || time.Since(began) > time.Second {
		t.Fatal("held a run with no wake heard")
	}
	woke := time.Now().Add(-WakeSettle + 300*time.Millisecond)
	heard := occurrence.Observed{ID: "1", Type: "woke", At: woke, Data: map[string]any{"asleep": "1h0m0s"}}
	woken, err := readWakes(context.Background(), a, sequencer.Fired{Observed: []occurrence.Observed{heard}})
	if err != nil || a.graph.writer.apply(&changeOf[*clockStream]{a.graph.clock(), woken}) != nil {
		t.Fatalf("hearing the wake: %v", err)
	}
	a.untilSettled(context.Background(), "r", waits)
	if since := time.Since(woke); since < WakeSettle || waited != 1 {
		t.Fatalf("a run started %s after the wake, and said %d times that it waits", since, waited)
	}
}
