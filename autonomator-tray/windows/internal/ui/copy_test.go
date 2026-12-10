package ui

import (
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func init() { afterCopied = func(func()) {} }

func clipboard(t *testing.T) *[]string {
	t.Helper()
	var got []string
	orig := copyToClipboard
	copyToClipboard = func(s string) { got = append(got, s) }
	t.Cleanup(func() { copyToClipboard = orig })
	return &got
}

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

func TestAHooksStatusIsCopyable(t *testing.T) {
	h, _, _ := newHookFor(t, "open-meet", openMeetReplies)
	got := clipboard(t)
	for _, b := range all[*widget.Button](h.Content()) {
		if b.Icon == theme.ContentCopyIcon() {
			test.Tap(b)
		}
	}
	if !slices.Contains(*got, "exit 1: calendar unreachable") || !slices.Contains(*got, "Opened Meet") {
		t.Fatalf("copied %q", *got)
	}
}
