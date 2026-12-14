package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestAnAutomationRowsLinesStartWhereItsNameDoes(t *testing.T) {
	test.NewTempApp(t)
	name, when := rowTitle("standup"), secondary("At 09:30, Monday through Friday")
	row := listRow("ok", false, theme.HistoryIcon(), container.NewHBox(name), []fyne.CanvasObject{when}, "Next: tomorrow 09:30", "", nil, func() {})
	w := test.NewWindow(row)
	defer w.Close()
	w.Resize(fyne.NewSize(700, 200))
	d := fyne.CurrentApp().Driver()
	if n, s := d.AbsolutePositionForObject(name).X, d.AbsolutePositionForObject(when).X; n-s > 1 || s-n > 1 {
		t.Fatalf("the name starts at %v, the line under it at %v", n, s)
	}
}

func TestANotificationsTextTakesOnlyTheLinesItNeeds(t *testing.T) {
	test.NewTempApp(t)
	short := clipped("Installed automatically.", 2).MinSize().Height
	long := clipped(strings.Repeat("it exited with status 1: offsite to ssh://host/srv/disk/backup ", 6), 2).MinSize().Height
	if short >= long {
		t.Fatalf("a one-line text is as tall as a long one: %v, %v", short, long)
	}
	if most := clipped(strings.Repeat("words ", 400), 2).MinSize().Height; most != long {
		t.Fatalf("a very long text isn't capped at two lines: %v, %v", most, long)
	}
}

func TestAWaitingNotificationShowsEveryLineUpToItsCap(t *testing.T) {
	test.NewTempApp(t)
	text := strings.Repeat("backup failed: offsite-repository unreachable ", 4)
	for width := float32(380); width <= 520; width += 5 {
		body := clipped(text, waitingLines)
		whole := secondary(text)
		w := test.NewWindow(container.NewVBox(body, whole))
		w.Resize(fyne.NewSize(width, 600))
		body.Refresh()
		if b, h := body.MinSize().Height, whole.MinSize().Height; b < h {
			t.Errorf("at %v wide the body is %v tall, its text %v", width, b, h)
		}
		w.Close()
	}
}
