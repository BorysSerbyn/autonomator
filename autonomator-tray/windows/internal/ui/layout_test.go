package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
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

func TestWhatTheCoreSaysFitsThePage(t *testing.T) {
	long := "donjon: can't read the latest release: " + strings.Repeat("the network is unreachable from there, ", 12)
	st := remoteStatus()
	st.Nodes[1].Summary = long
	rows := []contract.HookView{{RunStatusEntry: contract.RunStatusEntry{Name: "homelab:backup", Remote: "homelab", Summary: long, Health: "error"}}}
	stream := `{"name":"homelab:inbox","remote":"homelab","health":"error","summary":"` + long + `","dependents":[{"name":"homelab:backup"}],"problems":[{"text":"` + long + `","health":"error","action":"show-remotes"}]}`
	f := newFakeCLI(t, map[string]string{
		"streams show --json -- homelab:inbox": stream,
		"remotes list --json":                  `{"count":"1 remote","health":"attention","summary":"` + long + `","remotes":[{"name":"homelab","destination":"me@homelab","state":"connected","problems":[{"text":"` + long + `","fix":"` + long + `","health":"attention","action":"show-remotes"}]}]}`,
		"settings list --scope app --json":     "[]",
		"providers list --json": `[{"name":"desk","title":"desk","subtitle":"` + long + `","health":"error","enabled":true,"usage":{"text":"61% of the week","percent":61},
			"problems":[{"text":"` + long + `","fix":"` + long + `","health":"error","actions":[{"name":"check","label":"Check Again","command":["providers","check","desk"]}]}]}]`,
	})
	win := window(t)
	automations := NewHooks(f.CLI, win, now, shows("["+stream+"]"), st, func(string) {}, func(string) {}, func(string) {})
	automations.UpdateRows(rows)
	inbox := NewStream(f.CLI, win, now, "homelab:inbox", func() {}, func(string) {})
	inbox.UpdateRows(rows)
	settings := NewSettings(f.CLI, win, f.follow, now, now, "Acme Autonomator")
	settings.ShowRemotes()
	for name, page := range map[string]interface {
		Load()
		Content() fyne.CanvasObject
	}{"Automations": automations, "a stream": inbox, "Settings": settings} {
		page.Load()
		mustShow(t, page.Content(), "homelab", "the network is unreachable from there")
		if w := page.Content().MinSize().Width; w > 600 {
			t.Errorf("%s needs %v", name, w)
		}
	}
}
