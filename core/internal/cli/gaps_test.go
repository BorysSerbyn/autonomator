package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// A routine whose runs stand alone shows them and its gaps, offers Dismiss
// while it has some, and dismissing closes them.
func TestShowAndDismissGaps(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	a := enginetest.Load(t, cfg)
	_ = os.MkdirAll(a.Layout.Routines(), 0o700)
	src := "---\nautonomator.schedule: \"0 * * * *\"\nautonomator.each-run: stands-alone\nautonomator.catch-up-window: 7d\n---\nhi"
	if err := os.WriteFile(filepath.Join(a.Layout.Routines(), "timesheet.prompt"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	occ := lastHoursGap(t, a, "timesheet")
	path := a.Layout.RunStatus()
	if err := runstatus.Record(path, "timesheet", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess}, time.Now()); err != nil {
		t.Fatal(err)
	}
	recordGaps(t, a, "timesheet")

	d := cliJSON[RoutineDetail](t, cfg, "routines", "show", "timesheet")
	if d.EachRun != "stands-alone" || d.CatchUpWindow != "7d" || d.Gaps != 1 || len(d.GapList) != 1 ||
		d.GapList[0].Occurrence != occ || !slices.Contains(d.Actions, "dismiss") || d.Health != runstatus.HealthAttention {
		t.Fatalf("show: %+v", d)
	}
	if out, err := cli(t, cfg, "routines", "show", "timesheet"); err != nil || !strings.Contains(out, "  "+occ+"  ") {
		t.Fatalf("show lists the occurrence dismiss takes: %v\n%s", err, out)
	}
	got := cliJSON[Dismissed](t, cfg, "routines", "dismiss", "timesheet", occ)
	if len(got.Dismissed) != 1 || got.Gaps != 0 {
		t.Fatalf("dismiss: %+v", got)
	}
	d = cliJSON[RoutineDetail](t, cfg, "routines", "show", "timesheet")
	if d.Gaps != 0 || len(d.GapList) != 0 || slices.Contains(d.Actions, "dismiss") {
		t.Fatalf("after dismissing: %+v", d)
	}
	if _, err := cli(t, cfg, "routines", "dismiss", "timesheet"); err == nil {
		t.Fatal("dismissed without saying which")
	}
}

// lastHoursGap turns name (an hourly routine) on just before last hour's
// occurrence, its one gap (this hour's may still run), and returns it.
func lastHoursGap(t *testing.T, a *engine.App, name string) string {
	t.Helper()
	due := time.Now().Truncate(time.Hour).Add(-time.Hour)
	enginetest.TurnOn(t, a, name, "0 * * * *", due.Add(-time.Minute))
	return occurrence.Key(due)
}

// recordGaps records name's gaps in run status, as the scheduler does.
func recordGaps(t *testing.T, a *engine.App, name string) {
	t.Helper()
	x, err := a.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	gaps, err := a.Gaps(x, time.Now())
	if err == nil {
		err = runstatus.SetGaps(a.Layout.RunStatus(), name, gaps, time.Now())
	}
	if err != nil {
		t.Fatal(err)
	}
}

// A remote's dismiss answer and gap lists name its runs as the remote's.
func TestRemoteGapsAreQualified(t *testing.T) {
	o := origin{engine.RemoteView{Remote: "homelab", State: runstatus.RemoteConnected}}
	d := Dismissed{Routine: "timesheet", Dismissed: []runstatus.Gap{{Run: "timesheet/1"}}}
	qualify(o, &d)
	r := RoutineDetail{RoutineInfo: RoutineInfo{Name: "timesheet"}, GapList: []runstatus.Gap{{Run: "timesheet/1"}}}
	qualify(o, &r)
	if d.Routine != "homelab:timesheet" || d.Dismissed[0].Run != "homelab:timesheet/1" || r.GapList[0].Run != "homelab:timesheet/1" {
		t.Fatalf("%+v %+v", d, r.GapList)
	}
}

// catch-up: --dry-run lists what it would take; it's refused while one
// runs, while it isn't trusted, and for one whose runs supersede; its row
// offers it while it has gaps and none runs.
func TestCatchUpCommand(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	a := enginetest.Load(t, cfg)
	_ = os.MkdirAll(a.Layout.Routines(), 0o700)
	if err := a.InitTrust(); err != nil { // before the routines: they aren't trusted
		t.Fatal(err)
	}
	for name, each := range map[string]string{"timesheet": "stands-alone", "login": "supersedes-previous"} {
		src := "---\nautonomator.schedule: \"0 * * * *\"\nautonomator.each-run: " + each + "\n---\nhi"
		if err := os.WriteFile(filepath.Join(a.Layout.Routines(), name+".prompt"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	occ := lastHoursGap(t, a, "timesheet")
	path := a.Layout.RunStatus()
	_ = runstatus.Record(path, "timesheet", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess}, time.Now())
	recordGaps(t, a, "timesheet")

	dry := cliJSON[CatchUpOutput](t, cfg, "routines", "catch-up", "timesheet", "--dry-run")
	if !dry.DryRun || len(dry.Gaps) != 1 || dry.Gaps[0].Occurrence != occ || dry.Left != 0 {
		t.Fatalf("dry run: %+v", dry)
	}
	if d := cliJSON[RoutineDetail](t, cfg, "routines", "show", "timesheet"); !slices.Contains(d.Actions, "catch-up") {
		t.Fatalf("no catch-up action: %v", d.Actions)
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if _, err := cli(t, cfg, args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%v: %v, want it refused (%s)", args, err, want)
		}
	}
	unlock, err := filelock.Lock(a.Layout.CatchUpLock("timesheet"), false)
	if err != nil {
		t.Fatal(err)
	}
	refused("catching up already", "routines", "catch-up", "timesheet")
	unlock()
	refused("trusted", "routines", "catch-up", "timesheet")
	refused("replaces the last", "routines", "catch-up", "login")

	_ = runstatus.SetCatchingUp(path, "timesheet", &runstatus.CatchingUp{StartedAt: time.Now(), Left: 1}, time.Now())
	if d := cliJSON[RoutineDetail](t, cfg, "routines", "show", "timesheet"); slices.Contains(d.Actions, "catch-up") || d.CatchingUp == nil {
		t.Fatalf("catching up: %v %+v", d.Actions, d.CatchingUp)
	}
}
