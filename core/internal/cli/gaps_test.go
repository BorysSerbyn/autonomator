package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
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
	gaps, _ := history.Gaps(a.Layout.History(), "timesheet", slot.Add(-time.Hour))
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
