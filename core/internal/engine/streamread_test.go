package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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
