//go:build unix

package engine

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func TestATimeWhoseRunGoesBeforeTheFirstTickDoesntComeDueAgain(t *testing.T) {
	a := testApp(t)
	at := time.Now().AddDate(0, 0, -3).Truncate(time.Minute)
	addOnEvents(t, a, "monthly", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \""+at.Format("4 15 2 1")+" *\"\nstaleness: 200h\n", "true\n")
	setEnabled(t, a, "monthly", true)
	if err := (settings.Store{Path: a.Layout.Config()}).Set("history.retention-days", "1"); err != nil {
		t.Fatal(err)
	}
	ticksOf(t, a)(at.Add(-time.Hour))
	finished := at.Add(time.Second)
	recordRun(a, occurrence.At("monthly", occurrence.OnEvent, at), runstatus.Run{StartedAt: at, FinishedAt: &finished, Outcome: runstatus.OutcomeSuccess})
	a = a.reloaded(t)
	n := loaded(a).automation("monthly")
	ran := func() []archive.Filing { return ok(n.automator.runs.Listed())(t) }
	if len(ran()) != 1 {
		t.Fatalf("before: %+v", ran())
	}
	change := ok(n.prune(t.Context(), a, dispatch.Due{}))(t)
	if err := a.change(&changeOf[*automation]{n, change, deed{}}); err != nil || len(ran()) != 0 {
		t.Fatalf("kept past its days: %v %+v", err, ran())
	}
	p := pipelineOf(t, a)
	ticksOn(t, p)(time.Now())
	p.disp.Wait()
	if len(ran()) != 0 {
		t.Fatalf("it came due again: %+v", timesOf(t, a, "monthly"))
	}
}
