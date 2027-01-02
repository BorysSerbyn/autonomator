//go:build unix

package engine

import (
	"path/filepath"
	"testing"
)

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

func TestMyStreamRunsInPlaceOfTheAppsOwnOfItsName(t *testing.T) {
	for mode, program := range map[string]string{"live": "touch ran\nexec sleep 100\n", "poll": "touch ran\n"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			addOnEvents(t, a, "on-ping", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: pings}\n", "true\n")
			p := listen(t, a)
			synced(t, p)
			running := func(is bool) func() bool {
				return func() bool { _, runs := p.runner.Running("pings"); return runs == is }
			}
			waitUntil(t, "the app's own runs", running(true))
			setEnabled(t, a, "on-ping", false)
			addStream(t, a, "pings", "executable: ./watch\nmode: "+mode+"\n", program)
			setEnabled(t, a, "on-ping", true)
			waitUntil(t, "mine runs", func() bool { return exists(filepath.Join(a.Layout.StreamData("pings"), "ran")) })
			waitUntil(t, "only mine runs", running(mode == "live"))
		})
	}
}
