package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

var timesheetReplies = map[string]string{
	"routines show timesheet --json": "@routine-timesheet.json",
	"runs timesheet --limit 50 --json": `{"runs":[{"id":"timesheet/2026-11-19T170001","origin":"schedule","startedAt":"2026-11-19T17:00:01Z",` +
		`"outcome":"failed","reason":"chrono: 502 Bad Gateway","dismissed":true}]}`,
	"routines catch-up timesheet --dry-run --json": `{"routine":"timesheet","dryRun":true,"left":0,"gaps":[` +
		`{"occurrence":"2026-11-18T17:00:00Z","at":"2026-11-18T17:00:00Z","outcome":"missed","run":"timesheet/2026-11-18T170000"},` +
		`{"occurrence":"2026-11-19T17:00:00Z","at":"2026-11-19T17:00:00Z","outcome":"failed","run":"timesheet/2026-11-19T170001"}]}`,
}

func timesheetStatus(gaps int, catchingUp *contract.RunStatusCatchingUp) *contract.RunStatus {
	return &contract.RunStatus{Health: "attention", Entries: []contract.RunStatusEntry{{Name: "timesheet", Enabled: true, Health: "attention",
		Summary: "3 runs to catch up, the oldest Wed 18 Nov 17:00", Gaps: gaps, CatchingUp: catchingUp}}}
}

func TestResolveCatchesUp(t *testing.T) {
	f := newFakeCLI(t, with(timesheetReplies, map[string]string{
		"routines catch-up timesheet --json": `{"routine":"timesheet","left":0,"gaps":[]}`}))
	r := NewRoutine(f.CLI, window(t), now, RoutinesSection, "timesheet", func() {}, func(string) {})
	r.now = noon
	r.Update(timesheetStatus(3, nil))
	r.Load()
	c := r.Content()
	mustShow(t, c, "3 runs to catch up, the oldest Wed 18 Nov 17:00.", "Stands on its own (gaps within 14d)")
	test.Tap(button(t, c, resolveTitle))
	d := shownDialog(r.win)
	if d == nil {
		t.Fatal("no dialog")
	}
	mustShow(t, d, "Resolve missed occurrences of timesheet", "They're why timesheet is yellow", "What's the difference?")
	mustNotShow(t, d, catchUpExplain)
	test.Tap(all[*disclosure](d)[0])
	mustShow(t, d, catchUpExplain, dismissExplain)
	test.Tap(button(t, d, "Catch Up…"))
	d = shownDialog(r.win)
	mustShow(t, d, "Catch up timesheet", "Wed 18 Nov", "missed", "failed")
	mustNotShow(t, d, "more stay")
	test.Tap(button(t, d, "Catch Up 2"))
	f.mustHaveRun(t, "routines catch-up timesheet --dry-run --json", "routines catch-up timesheet --json")
	if shownDialog(r.win) != nil {
		t.Fatal("the dialog stayed")
	}
	catchingUp := &contract.RunStatusCatchingUp{StartedAt: time.Now(), Done: 1, Failed: 1, Left: 1, Text: "Caught up 1 of 3; 1 failed"}
	v := viewIn(t, "routine-timesheet.json")
	v.CatchingUp = catchingUp
	v.Actions = append(v.Actions, contract.Action{Name: "stop", Label: "Stop", Command: []string{"stop", "timesheet"}})
	f.answer(t, "routines show timesheet --json", marshalled(t, v))
	r.Update(timesheetStatus(3, catchingUp))
	c = r.Content()
	mustShow(t, c, "Catching up", "Caught up 1 of 3; 1 failed")
	button(t, c, "Stop")
	r.ShowTab(RunsTab)
	mustShow(t, r.Content(), "dismissed")
}

func TestResolveDismissesAll(t *testing.T) {
	f := newFakeCLI(t, with(timesheetReplies, map[string]string{
		"routines catch-up timesheet --dry-run --json": `{"routine":"timesheet","dryRun":true,"left":7,"gaps":[` +
			`{"occurrence":"2026-11-18T17:00:00Z","at":"2026-11-18T17:00:00Z","outcome":"missed","run":"r"}]}`,
		"routines dismiss timesheet --all --json": `{"routine":"timesheet","dismissed":[],"gaps":0}`}))
	r := NewRoutine(f.CLI, window(t), now, RoutinesSection, "timesheet", func() {}, func(string) {})
	r.Update(timesheetStatus(3, nil))
	r.Resolve()
	r.Load()
	d := shownDialog(r.win)
	if d == nil {
		t.Fatal("no dialog once it was read")
	}
	test.Tap(button(t, d, "Catch Up…"))
	mustShow(t, shownDialog(r.win), "7 more stay missed after these")
	test.Tap(button(t, shownDialog(r.win), "Cancel"))
	r.Resolve()
	test.Tap(button(t, shownDialog(r.win), "Dismiss…"))
	d = shownDialog(r.win)
	mustShow(t, d, "Dismiss missed occurrences of timesheet", "chrono: 502 Bad Gateway", "It can't be undone.")
	test.Tap(button(t, d, "Dismiss All"))
	f.mustHaveRun(t, "routines dismiss timesheet --all --json")

	standup, _, _ := newRoutineFor(t, "standup", standupReplies)
	mustNotShow(t, standup.Content(), resolveTitle)
}
