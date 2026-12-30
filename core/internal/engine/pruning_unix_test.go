//go:build unix

package engine

import (
	"errors"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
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
	before := pipelineOf(t, a)
	ticksOn(t, before)(at.Add(-time.Hour))
	before.loop.Going.Wait()
	before.stop()
	finished := at.Add(time.Second)
	recordRun(a, occurrence.At("monthly", occurrence.OnEvent, at), runstatus.Run{StartedAt: at, FinishedAt: &finished, Outcome: runstatus.OutcomeSuccess})
	a = a.reloaded(t)
	n := loaded(a).automation("monthly")
	ran := func() []archive.Filing { return ok(n.history().runs.Listed())(t) }
	if len(ran()) != 1 {
		t.Fatalf("before: %+v", ran())
	}
	for range 2 {
		if err := errors.Join(decidedNow(a, n.history(), n.history().prune), decidedNow(a, n.toDo(), n.toDo().prune)); err != nil {
			t.Fatal(err)
		}
	}
	if len(ran()) != 0 {
		t.Fatalf("kept past its days: %+v", ran())
	}
	p := pipelineOf(t, a)
	ticksOn(t, p)(time.Now())
	p.loop.Going.Wait()
	if len(ran()) != 0 {
		t.Fatalf("it came due again: %+v", timesOf(t, a, "monthly"))
	}
}
