package engine

import (
	"os"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
)

func TestAnAutomationMissingFromOneLoadKeepsItsTrustAndRuns(t *testing.T) {
	a := testApp(t)
	x := writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	at := time.Now()
	recordRan(t, a, "standup", runstatus.Run{ID: "r1", StartedAt: at, FinishedAt: &at, Outcome: runstatus.OutcomeSuccess})
	aside := x.Path() + ".aside"
	if err := os.Rename(x.Path(), aside); err != nil {
		t.Fatal(err)
	}
	a.Reread()
	a.LoadInstallations()
	if err := a.change(&notificationsPruned{At: at}); err != nil {
		t.Fatal(err)
	}
	restarted(a)
	if err := os.Rename(aside, x.Path()); err != nil {
		t.Fatal(err)
	}
	a.Reread()
	a.LoadInstallations()
	if why, err := a.Untrusted(x); !why.IsZero() || err != nil {
		t.Fatalf("its trust was lost: %v %v", why, err)
	}
	if run := lastRunOf(a, "standup"); run == nil || run.ID != "r1" {
		t.Fatalf("its runs were lost: %+v", run)
	}
	if _, err := a.Delete(store.Writers(), Hooks, "standup"); err != nil {
		t.Fatal(err)
	}
	x = writeUntrusted(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\n")
	if why, _ := a.Untrusted(x); why.IsZero() || lastRunOf(a, "standup") != nil {
		t.Fatal("a deleted automation's trust or runs came back with one of its name")
	}
}
