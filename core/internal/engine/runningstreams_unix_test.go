//go:build unix

package engine

import "testing"

func TestAStreamRunsWhileSomethingListensToIt(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "sleep 100\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "true\n")
	p := pipelineOf(t, a)
	runs := func() bool { _, runs := p.runner.Running("cal"); return runs }
	if runs() {
		t.Fatal("it runs before streams can")
	}
	if synced(t, p); !runs() {
		t.Fatal("it's listened to, and doesn't run once streams can")
	}
	for _, on := range []bool{false, true} {
		if setEnabled(t, a, "open-meet", on); runs() != on {
			t.Fatalf("the one that listens is on: %v, and it runs: %v", on, runs())
		}
	}
}
