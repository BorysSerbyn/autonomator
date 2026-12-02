package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// No test's copy button resets on a timer of its own: one firing during a
// later test would race with it.
func init() { afterCopied = func(func()) {} }

// A copy button copies its text, and shows a tick for a moment after.
func TestCopyButtonCopies(t *testing.T) {
	test.NewTempApp(t)
	var got []string
	orig := copyToClipboard
	var reset func()
	origAfter := afterCopied
	copyToClipboard = func(s string) { got = append(got, s) }
	afterCopied = func(f func()) { reset = f }
	t.Cleanup(func() { copyToClipboard, afterCopied = orig, origAfter })
	b := copyButton("the run's reply")
	test.Tap(b)
	if len(got) != 1 || got[0] != "the run's reply" {
		t.Fatalf("copied %q", got)
	}
	if b.Icon != theme.ConfirmIcon() || reset == nil {
		t.Fatalf("no tick after copying")
	}
	reset()
	if b.Icon != theme.ContentCopyIcon() {
		t.Errorf("the tick stayed")
	}
}

// clipboard records what's copied for the rest of the test.
func clipboard(t *testing.T) *[]string {
	t.Helper()
	var got []string
	orig := copyToClipboard
	copyToClipboard = func(s string) { got = append(got, s) }
	t.Cleanup(func() { copyToClipboard = orig })
	return &got
}

// copyButtons are content's copy buttons (showing their tick or not).
func copyButtons(content fyne.CanvasObject) []*widget.Button {
	var out []*widget.Button
	for _, b := range all[*widget.Button](content) {
		if b.Icon == theme.ContentCopyIcon() || b.Icon == theme.ConfirmIcon() {
			out = append(out, b)
		}
	}
	return out
}

// canSelect is whether content shows s in a label that can be selected.
func canSelect(content fyne.CanvasObject, s string) bool {
	for _, l := range all[*widget.Label](content) {
		if l.Text == s && l.Selectable {
			return true
		}
	}
	return false
}

// mustCopy taps each copy button until one copies s.
func mustCopy(t *testing.T, content fyne.CanvasObject, s string) {
	t.Helper()
	got := clipboard(t)
	for _, b := range copyButtons(content) {
		test.Tap(b)
		if n := len(*got); n > 0 && (*got)[n-1] == s {
			return
		}
	}
	t.Errorf("no copy button copies %q (copied %q)", s, *got)
}

// A menu's items copy their texts; an empty one has no item, and nothing
// to copy, no menu.
func TestCopyMenuCopiesEachText(t *testing.T) {
	got := clipboard(t)
	m := copyMenu([]copyItem{{"Copy Status", "Failing"}, {"Copy Reason", ""}, {"Copy Error", "exit 1"}})
	if m == nil || len(m.Items) != 2 || m.Items[0].Label != "Copy Status" || m.Items[1].Label != "Copy Error" {
		t.Fatalf("menu %+v", m)
	}
	m.Items[1].Action()
	if strings.Join(*got, ",") != "exit 1" {
		t.Fatalf("copied %q", *got)
	}
	if copyMenu([]copyItem{{"Copy Reason", ""}}) != nil {
		t.Error("a menu with nothing to copy")
	}
}

// A hook's and a watcher's rows: a right-click copies the hook's summary and
// last run's reason, and why the watcher is failing.
func TestListRowsCopyTheirStatus(t *testing.T) {
	w := window(t)
	got := clipboard(t)
	h := NewHooks(newFakeCLI(t, hooksReplies).CLI, now, func(string) {}, func(string) {}, func(string) {})
	h.now = noon
	h.Load()
	h.Update(statusFrom(t, "status-hooks.json"))
	w.SetContent(h.Content())
	rows := all[*linkRow](h.Content())
	if len(rows) != 4 {
		t.Fatalf("%d rows", len(rows))
	}
	rows[1].TappedSecondary(&fyne.PointEvent{})
	if top := w.Canvas().Overlays().Top(); top == nil {
		t.Fatal("a right-click shows no menu")
	} else {
		mustShow(t, top, "Copy Status", "Copy Reason")
	}
	m := copyMenu(rows[1].copies)
	for _, it := range m.Items {
		it.Action()
	}
	copyMenu(rows[3].copies).Items[0].Action()
	if strings.Join(*got, "|") != "Waiting for events|Opened Meet|exit 1: no token" {
		t.Fatalf("copied %q", *got)
	}
}

// A hook's status: why its watcher is failing and its last run's reason
// can be selected, and copied with a button.
func TestAHooksStatusIsCopyable(t *testing.T) {
	h, _, _ := newHookFor(t, "open-meet", openMeetReplies)
	c := h.Content()
	for _, s := range []string{"exit 1: calendar unreachable", "Opened Meet", "Waiting for events"} {
		if !canSelect(c, s) {
			t.Errorf("%q can't be selected", s)
		}
	}
	mustCopy(t, c, "exit 1: calendar unreachable")
	mustCopy(t, c, "Opened Meet")
}

// A watcher's error, a routine's problem and a banner's message can be
// selected, and copied with a button.
func TestErrorsAndBannersAreCopyable(t *testing.T) {
	test.NewTempApp(t)
	for _, o := range []fyne.CanvasObject{errorRow("it isn't trusted"), banner("Couldn't read setup", "it isn't trusted")} {
		if !canSelect(o, "it isn't trusted") {
			t.Error("it can't be selected")
		}
		mustCopy(t, o, "it isn't trusted")
	}
}

// A setup step's status: a right-click on its row copies it, whether the
// row opens (a disclosure) or holds its button.
func TestSetupStepsCopyTheirStatus(t *testing.T) {
	s, _, _ := newSetupFor(t, map[string]string{
		"setup --json":                     "@setup-signin.json",
		"settings list --scope app --json": "@settings.json",
	})
	c := s.Content()
	var statuses []string
	for _, a := range all[*copyArea](c) {
		statuses = append(statuses, a.copies[0].text)
	}
	for _, d := range all[*disclosure](c) {
		if len(d.copies) > 0 {
			statuses = append(statuses, d.copies[0].text)
		}
	}
	for _, step := range s.steps {
		found := false
		for _, st := range statuses {
			found = found || st == step.Status
		}
		if !found {
			t.Errorf("%s's status %q isn't copied by its row", step.Title, step.Status)
		}
	}
}
