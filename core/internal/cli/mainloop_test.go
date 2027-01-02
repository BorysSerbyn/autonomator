package cli

import (
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestTheMainLoopIsTheSameDrawingWhateverTheStatusIs(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	enginetest.AddHook(t, a, "standup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: 0 3 * * *\n", "exit 1\n", true)
	health := func() runstatus.Health {
		return cliJSON[runstatus.Status](t, cfg, "status", "--detail", "automations", "--width", "760", "--height", "720").Nodes[0].Status.Health
	}
	drawn := func() string {
		return mustCLI(t, cfg, "status", "--detail", "main-loop", "--width", "760", "--height", "720", "--json")
	}
	was, is := health(), drawn()
	cliFails(t, cfg, "exited with status 1", "run", "standup")
	if now := health(); now == was {
		t.Fatalf("a run failed, and the app is still %s", now)
	}
	if drawn() != is {
		t.Error("the status changed, so the main loop is drawn again")
	}
}
