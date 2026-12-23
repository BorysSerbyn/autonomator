package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestABuiltInStreamHandsAnEventOnOnceAcrossARestart(t *testing.T) {
	a := testApp(t)
	read := func() int {
		t.Helper()
		r := &streamReading{Name: appevents.Stream.Name, Read: streams.Read{At: time.Now(), Events: []occurrence.Observed{{ID: "n1"}}}}
		if err := a.graph.loop.apply(r); err != nil {
			t.Fatal(err)
		}
		return len(r.fresh)
	}
	if read() != 1 {
		t.Fatal("a new event isn't handed on")
	}
	restarted(a)
	if read() != 0 {
		t.Fatal("app-events handed on again what it printed before the restart")
	}
}

func TestAnEditToAFileOfMineLeavesWhatTheAppsOwnStreamsAreFailingOf(t *testing.T) {
	a := testApp(t)
	failed := &streamReading{Name: watchingTheStatus, Read: streams.Read{At: time.Now(), Failed: said.T("it stopped")}}
	if err := a.graph.loop.apply(failed); err != nil {
		t.Fatal(err)
	}
	writePrompt(t, a, "sheet", "autonomator.schedule: \"0 9 * * *\"\n")
	if err := a.graph.loop.apply(a.Layout.readFor(takenIn{All: true})); err != nil {
		t.Fatal(err)
	}
	if got := a.graph.streamLog(watchingTheStatus).Failing(); got == nil || got.Error != "it stopped" {
		t.Fatalf("after the edit it fails of %+v", got)
	}
}
