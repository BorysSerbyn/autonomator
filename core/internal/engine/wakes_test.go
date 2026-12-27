package engine

import (
	"context"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

func TestRunsWaitForTheNetworkAfterAWake(t *testing.T) {
	a := testApp(t)
	if began := time.Now(); !a.untilSettled(context.Background(), "r") || time.Since(began) > time.Second {
		t.Fatal("held a run with no wake heard")
	}
	woke := time.Now().Add(-WakeSettle + 300*time.Millisecond)
	heard := occurrence.Observed{ID: "1", Type: "woke", At: woke, Data: map[string]any{"asleep": "1h0m0s"}}
	woken, err := readWakes(context.Background(), a, dispatch.Due{Occurrence: occurrence.Of("read the wakes", occurrence.OnEvent, heard)})
	if err != nil || a.graph.writer.apply(&changeOf[*clockStream]{a.graph.clock(), woken, deed{}}) != nil {
		t.Fatalf("hearing the wake: %v", err)
	}
	a.untilSettled(context.Background(), "r")
	if since := time.Since(woke); since < WakeSettle {
		t.Fatalf("a run started %s after the wake", since)
	}
}
