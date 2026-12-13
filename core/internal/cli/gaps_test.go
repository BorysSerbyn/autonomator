package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func lastHoursGap(t *testing.T, a *engine.App, name string) string {
	t.Helper()
	due := time.Now().Truncate(time.Hour).Add(-time.Hour)
	enginetest.TurnOn(t, a, name, "0 * * * *", due.Add(-time.Minute))
	return occurrence.Key(due)
}

func recordGaps(t *testing.T, a *engine.App, name string) {
	t.Helper()
	x := ok(a.Runnable(name))(t)
	gaps, err := a.Gaps(x, time.Now())
	if err == nil {
		err = runstatus.SetGaps(a.Layout.RunStatus(), name, gaps, time.Now())
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestGapsCommands(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	a := enginetest.Load(t, cfg)
	_ = os.MkdirAll(a.Layout.Automations(), 0o700)
	for name, each := range map[string]string{"timesheet": "stands-alone", "login": "supersedes-previous"} {
		src := "---\nautonomator.schedule: \"0 * * * *\"\nautonomator.each-run: " + each + "\nautonomator.catch-up-window: 7d\n---\nhi"
		enginetest.WritePrompt(t, a.Layout.Automations(), name, src)
	}
	occ := lastHoursGap(t, a, "timesheet")
	path := a.Layout.RunStatus()
	_ = runstatus.Record(path, "timesheet", runstatus.Shown{Section: "routines", SectionTitle: "Routine", Noun: "routine", Icon: "routine"}, runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess}, time.Now())
	recordGaps(t, a, "timesheet")

	cliSays(t, cfg, "  "+occ+"  ", "routines", "show", "timesheet")
	d := cliJSON[views.HookView](t, cfg, "routines", "show", "timesheet")
	if d.Gaps != 1 || d.GapList[0].Occurrence != occ || !d.Actions.Has("dismiss") || !d.Actions.Has("catch-up") || d.Summary != "Needs turning on" {
		t.Fatalf("show: %+v", d)
	}
	if dry := cliJSON[CatchUpOutput](t, cfg, "routines", "catch-up", "timesheet", "--dry-run"); !dry.DryRun || len(dry.Gaps) != 1 || dry.Gaps[0].Occurrence != occ {
		t.Fatalf("dry run: %+v", dry)
	}
	unlock := ok(filelock.Lock(a.Layout.CatchUpLock("timesheet"), false))(t)
	for want, args := range map[string][]string{"catching up already": {"catch-up", "timesheet"}, "replaces the last": {"catch-up", "login"}, "": {"dismiss", "timesheet"}} {
		cliFails(t, cfg, want, append([]string{"routines"}, args...)...)
	}
	unlock()
	cliFails(t, cfg, "trusted", "routines", "catch-up", "timesheet")
	if got := cliJSON[Dismissed](t, cfg, "routines", "dismiss", "timesheet", occ); len(got.Dismissed) != 1 || got.Gaps != 0 {
		t.Fatalf("dismiss: %+v", got)
	}
	if d := cliJSON[views.HookView](t, cfg, "routines", "show", "timesheet"); d.Gaps != 0 || d.Actions.Has("dismiss") {
		t.Fatalf("after dismissing: %+v", d)
	}
}
