package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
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
