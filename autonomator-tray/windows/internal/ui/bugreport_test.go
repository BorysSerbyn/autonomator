package ui

import (
	"errors"
	"maps"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func with(replies map[string]string, more map[string]string) map[string]string {
	out := maps.Clone(replies)
	maps.Copy(out, more)
	return out
}

func shownDialog(w fyne.Window) fyne.CanvasObject {
	return w.Canvas().Overlays().Top()
}

const standupLogs = `{"path":"/home/me/.acme/reports/standup-logs-2026-11-21T120000.zip","name":"standup",
	"runs":["standup/2026-11-21T092001","standup/2026-11-20T092001"],"files":[{"name":"about.txt","bytes":300}]}`

func TestExportLogs(t *testing.T) {
	r, f, _ := newRoutineFor(t, "standup", with(standupReplies, map[string]string{"routines logs standup --json": standupLogs}))
	var opened []string
	r.bugs.openURL = func(u string) error { opened = append(opened, u); return nil }
	test.Tap(button(t, r.Content(), "Export Logs…"))
	f.mustHaveRun(t, "routines logs standup --json")
	if len(opened) != 1 || opened[0] != "file:///home/me/.acme/reports" {
		t.Fatalf("opened %q", opened)
	}
	d := shownDialog(r.win)
	if d == nil {
		t.Fatal("no dialog")
	}
	mustShow(t, d, "Logs Exported", "now open in your file manager", "standup-logs-2026-11-21T120000.zip",
		"the routine's file, its latest 2 runs", "read it before sharing it")
	test.Tap(button(t, d, "Done"))
	if shownDialog(r.win) != nil {
		t.Fatal("the dialog stayed")
	}

	r.bugs.openURL = func(string) error { return errors.New("no file manager") }
	test.Tap(button(t, r.Content(), "Export Logs…"))
	mustShow(t, shownDialog(r.win), "Couldn't open its folder: no file manager", "Saved here:", "standup-logs-")
}

func reportForm(t *testing.T, content fyne.CanvasObject, win fyne.Window) (fyne.CanvasObject, []*widget.Entry, *widget.Check) {
	t.Helper()
	test.Tap(button(t, content, "Report a Bug…"))
	d := shownDialog(win)
	if d == nil {
		t.Fatal("no dialog")
	}
	entries := all[*widget.Entry](d)
	checks := all[*widget.Check](d)
	if len(entries) != 2 || len(checks) != 1 {
		t.Fatalf("%d entries, %d checks", len(entries), len(checks))
	}
	return d, entries, checks[0]
}

func TestReportABug(t *testing.T) {
	report := `{"repo":"acme/auto","url":"https://github.com/acme/auto/issues/new?title=x","title":"Posts twice","body":"b",
		"logs":{"path":"/home/me/.acme/reports/standup-logs-2026-11-21T120000.zip","name":"standup","runs":[],"files":[]},"opened":true}`
	r, f, _ := newRoutineFor(t, "standup", with(standupReplies, map[string]string{
		"routines report standup --title=Posts twice --description=It posted the report twice. --include-logs --json": report}))
	d, entries, attach := reportForm(t, r.Content(), r.win)
	mustShow(t, d, "Report a Bug in standup", "Title", "What happened", "Attach logs",
		"filed from your own GitHub account, and is public if the repository is")
	mustNotShow(t, d, "read them before attaching them")
	if attach.Checked {
		t.Fatal("Attach logs is on by default")
	}
	attach.SetChecked(true)
	mustShow(t, d, "The logs may hold the routine's text and tool results", "read them before attaching them")
	entries[0].SetText("Posts twice")
	entries[1].SetText("It posted the report twice.")
	test.Tap(button(t, d, "Open on GitHub"))
	f.mustHaveRun(t, "routines report standup --title=Posts twice --description=It posted the report twice. --include-logs --json")
	mustShow(t, d, "The issue is open in your browser", "Drag standup-logs-2026-11-21T120000.zip onto the issue before submitting it")
	test.Tap(button(t, d, "Done"))
	if shownDialog(r.win) != nil || r.bugs.report != nil {
		t.Fatal("the dialog stayed")
	}
}
