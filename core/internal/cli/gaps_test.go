package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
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
	if err != nil {
		t.Fatal(err)
	}
	enginetest.Ran(t, a, name, func(r *runstatus.Ran) { r.Gaps, r.OldestGap = runstatus.GapsOf(gaps) })
}

func TestGapsCommands(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	a := enginetest.Load(t, cfg)
	_ = os.MkdirAll(a.Layout.Automations(), 0o700)
	for name, each := range map[string]string{"timesheet": "stands-alone", "login": "supersedes-previous"} {
		src := "---\nautonomator.schedule: \"0 * * * *\"\nautonomator.each-run: " + each + "\nautonomator.catch-up-window: 7d\n---\nhi"
		enginetest.WritePrompt(t, a.Layout.Automations(), name, src)
	}
	occ := lastHoursGap(t, a, "timesheet")
	enginetest.Record(t, a, "timesheet", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess})
	recordGaps(t, a, "timesheet")

	cliSays(t, cfg, "  "+occ+"  ", "routines", "show", "timesheet")
	d := cliJSON[views.HookView](t, cfg, "routines", "show", "timesheet")
	if d.Gaps != 1 || d.GapList[0].Occurrence != occ || !d.Actions.Has("dismiss") || !d.Actions.Has("catch-up") || !strings.Contains(d.Summary, "isn't trusted") {
		t.Fatalf("show: %+v", d)
	}
	if dry := cliJSON[CatchUpOutput](t, cfg, "routines", "catch-up", "timesheet", "--dry-run"); !dry.DryRun || len(dry.Gaps) != 1 || dry.Gaps[0].Occurrence != occ {
		t.Fatalf("dry run: %+v", dry)
	}
	enginetest.Ran(t, a, "timesheet", func(r *runstatus.Ran) { r.CatchingUp = &runstatus.CatchingUp{StartedAt: time.Now()} })
	for want, args := range map[string][]string{"catching up already": {"catch-up", "timesheet"}, "replaces the last": {"catch-up", "login"}, "": {"dismiss", "timesheet"}} {
		cliFails(t, cfg, want, append([]string{"routines"}, args...)...)
	}
	enginetest.Ran(t, a, "timesheet", func(r *runstatus.Ran) { r.CatchingUp = nil })
	cliFails(t, cfg, "trusted", "routines", "catch-up", "timesheet")
	if got := cliJSON[Dismissed](t, cfg, "routines", "dismiss", "timesheet", occ); len(got.Dismissed) != 1 || got.Gaps != 0 {
		t.Fatalf("dismiss: %+v", got)
	}
	if d := cliJSON[views.HookView](t, cfg, "routines", "show", "timesheet"); d.Gaps != 0 || d.Actions.Has("dismiss") {
		t.Fatalf("after dismissing: %+v", d)
	}
}
