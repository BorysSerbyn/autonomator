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
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// A routine whose runs stand alone shows them and its gaps, offers Dismiss
// while it has some, and dismissing closes them.
func TestShowAndDismissGaps(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	a := enginetest.Load(t, cfg)
	_ = os.MkdirAll(a.Layout.Routines(), 0o700)
	src := "---\nautomator.schedule: \"0 9 * * *\"\nautomator.each-run: stands-alone\nautomator.catch-up-window: 7d\n---\nhi"
	if err := os.WriteFile(filepath.Join(a.Layout.Routines(), "timesheet.prompt"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	slot := time.Now().Add(-26 * time.Hour).Truncate(time.Minute)
	e := history.Entry{Routine: "timesheet", Trigger: "schedule", For: &slot, Occurrence: history.OccurrenceAt(slot), StartedAt: slot, Outcome: runstatus.OutcomeMissed}
	if err := history.Save(a.Layout.History(), e); err != nil {
		t.Fatal(err)
	}
	gaps, _ := history.Gaps(a.Layout.History(), "timesheet", slot.Add(-time.Hour), nil)
	path := a.Layout.RunStatus()
	if err := runstatus.Record(path, "timesheet", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := runstatus.SetGaps(path, "timesheet", gaps, time.Now()); err != nil {
		t.Fatal(err)
	}

	d := cliJSON[RoutineDetail](t, cfg, "routines", "show", "timesheet")
	if d.EachRun != "stands-alone" || d.CatchUpWindow != "7d" || d.Gaps != 1 || len(d.GapList) != 1 ||
		d.GapList[0].Occurrence != e.Occurrence || !slices.Contains(d.Actions, "dismiss") || d.Health != runstatus.HealthAttention {
		t.Fatalf("show: %+v", d)
	}
	got := cliJSON[Dismissed](t, cfg, "routines", "dismiss", "timesheet", e.Occurrence)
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
		src := "---\nautomator.schedule: \"0 9 * * *\"\nautomator.each-run: " + each + "\n---\nhi"
		if err := os.WriteFile(filepath.Join(a.Layout.Routines(), name+".prompt"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	slot := time.Now().Add(-26 * time.Hour).Truncate(time.Minute)
	e := history.Entry{Routine: "timesheet", Trigger: "schedule", For: &slot, Occurrence: history.OccurrenceAt(slot), StartedAt: slot, Outcome: runstatus.OutcomeMissed}
	if err := history.Save(a.Layout.History(), e); err != nil {
		t.Fatal(err)
	}
	gaps, _ := history.Gaps(a.Layout.History(), "timesheet", slot.Add(-time.Hour), nil)
	path := a.Layout.RunStatus()
	_ = runstatus.Record(path, "timesheet", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeSuccess}, time.Now())
	_ = runstatus.SetGaps(path, "timesheet", gaps, time.Now())

	dry := cliJSON[CatchUpOutput](t, cfg, "routines", "catch-up", "timesheet", "--dry-run")
	if !dry.DryRun || len(dry.Gaps) != 1 || dry.Gaps[0].Occurrence != e.Occurrence || dry.Left != 0 {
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
