package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/automator-tray/internal/cli"
)

var timesheetReplies = map[string]string{
	"routines show timesheet --json": "@routine-timesheet.json",
	"runs timesheet --limit 50 --json": `{"runs":[{"id":"timesheet/2026-11-19T170001","trigger":"schedule","startedAt":"2026-11-19T17:00:01Z",` +
		`"outcome":"failed","reason":"chrono: 502 Bad Gateway","dismissed":true}]}`,
	"routines catch-up timesheet --dry-run --json": `{"routine":"timesheet","dryRun":true,"left":0,"gaps":[` +
		`{"occurrence":"2026-11-18T17:00:00Z","at":"2026-11-18T17:00:00Z","outcome":"missed","run":"timesheet/2026-11-18T170000"},` +
		`{"occurrence":"2026-11-19T17:00:00Z","at":"2026-11-19T17:00:00Z","outcome":"failed","run":"timesheet/2026-11-19T170001"}]}`,
}

func timesheetStatus(gaps int, catchingUp *cli.CatchingUp) *cli.RunStatus {
	return &cli.RunStatus{Health: "attention", Routines: []cli.RoutineStatus{{Name: "timesheet", Enabled: true, Health: "attention",
		Summary: "3 runs to catch up, the oldest Wed 18 Nov 17:00", Gaps: gaps, CatchingUp: catchingUp}}}
}

// One whose runs stand alone and has gaps: Resolve Missed Occurrences…
// beside Run Now, yellow, with why it's yellow; its runs say how they
// relate. The dialog offers Catch Up and Dismiss, explained when asked;
// Catch Up lists what the core would take and runs `catch-up`.
func TestResolveCatchesUp(t *testing.T) {
	f := newFakeCLI(t, with(timesheetReplies, map[string]string{
		"routines catch-up timesheet --json": `{"routine":"timesheet","left":0,"gaps":[]}`}))
	r := NewRoutine(f.CLI, window(t), now, "timesheet", func() {})
	r.now = noon
	r.Update(timesheetStatus(3, nil))
	r.Load()
	c := r.Content()
	mustShow(t, c, "Yellow: 3 missed occurrences to catch up or dismiss.", "Each run stands on its own",
		"(for 14d)", "3 missed occurrences: why it's yellow")
	test.Tap(button(t, c, resolveTitle))
	d := shownDialog(r.win)
	if d == nil {
		t.Fatal("no dialog")
	}
	mustShow(t, d, "Resolve missed occurrences of timesheet", "3 missed occurrences, the oldest Wed 18 Nov",
		"they're why timesheet is yellow", "What's the difference?")
	mustNotShow(t, d, catchUpExplain)
	test.Tap(all[*disclosure](d)[0])
	mustShow(t, d, catchUpExplain, dismissExplain)
	test.Tap(button(t, d, "Catch Up…"))
	mustShow(t, d, "Catch up timesheet", "Wed 18 Nov", "missed", "failed")
	mustNotShow(t, d, "more stay")
	test.Tap(button(t, d, "Catch Up 2"))
	f.mustHaveRun(t, "routines catch-up timesheet --dry-run --json", "routines catch-up timesheet --json")
	if shownDialog(r.win) != nil {
		t.Fatal("the dialog stayed")
	}
	// Under way: how far it got, and Stop.
	r.Update(timesheetStatus(3, &cli.CatchingUp{StartedAt: time.Now(), Done: 1, Failed: 1, Left: 1}))
	mustShow(t, r.Content(), "Catching up", "Caught up 1 of 3 · 1 failed again · 1 to go")
	// Runs are listed as any; one whose occurrence was dismissed says so.
	r.ShowTab(RunsTab)
	mustShow(t, r.Content(), "dismissed")
}

// Dismiss lists every gap and dismisses them all; more than Catch Up
// takes says how many are left; none is offered without the actions.
func TestResolveDismissesAll(t *testing.T) {
	f := newFakeCLI(t, with(timesheetReplies, map[string]string{
		"routines catch-up timesheet --dry-run --json": `{"routine":"timesheet","dryRun":true,"left":7,"gaps":[` +
			`{"occurrence":"2026-11-18T17:00:00Z","at":"2026-11-18T17:00:00Z","outcome":"missed","run":"r"}]}`,
		"routines dismiss timesheet --all --json": `{"routine":"timesheet","dismissed":[],"gaps":0}`}))
	r := NewRoutine(f.CLI, window(t), now, "timesheet", func() {})
	r.Update(timesheetStatus(3, nil))
	r.Resolve() // from its yellow reason: once it's read
	r.Load()
	d := shownDialog(r.win)
	if d == nil {
		t.Fatal("no dialog once it was read")
	}
	test.Tap(button(t, d, "Catch Up…"))
	mustShow(t, d, "7 more stay missed after these")
	test.Tap(button(t, d, "Back"))
	test.Tap(button(t, d, "Dismiss…"))
	mustShow(t, d, "Dismiss 3 missed occurrences", "chrono: 502 Bad Gateway", "It can't be undone.")
	test.Tap(button(t, d, "Dismiss All"))
	f.mustHaveRun(t, "routines dismiss timesheet --all --json")

	standup, _, _ := newRoutineFor(t, "standup", standupReplies)
	mustNotShow(t, standup.Content(), resolveTitle)
}
