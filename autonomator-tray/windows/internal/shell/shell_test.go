package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/tray"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/nav"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/windows/internal/ui"
)

func now(work func() func()) { work()() }

func fakeCLI(t *testing.T) (cli.CLI, func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := fmt.Sprintf("#!/bin/sh\necho \"$*\" >> '%s'\necho '{}'\n", log)
	path := filepath.Join(dir, "acme-auto")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return cli.CLI{Path: path, Command: "acme-auto"}, func() []string {
		b, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

func newShell(t *testing.T) (*Shell, fyne.Window, func() []string) {
	t.Helper()
	c, ran := fakeCLI(t)
	w := test.NewTempApp(t).NewWindow("Acme")
	s := New(c, w, now, "Acme")
	w.SetContent(s.Content())
	w.Resize(fyne.NewSize(960, 760))
	return s, w, ran
}

func buttons(o fyne.CanvasObject) map[string]*widget.Button {
	found := map[string]*widget.Button{}
	var walk func(fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch x := o.(type) {
		case *widget.Button:
			found[x.Text] = x
		case *fyne.Container:
			for _, c := range x.Objects {
				walk(c)
			}
		case *container.Scroll:
			walk(x.Content)
		}
	}
	walk(o)
	return found
}

func texts(o fyne.CanvasObject) []string {
	var found []string
	var walk func(fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch x := o.(type) {
		case *canvas.Text:
			found = append(found, strings.TrimSpace(x.Text))
		case *fyne.Container:
			for _, c := range x.Objects {
				walk(c)
			}
		case *container.Scroll:
			walk(x.Content)
		}
	}
	walk(o)
	return found
}

func TestEachScreenShowsInItsSection(t *testing.T) {
	s, w, _ := newShell(t)
	for _, c := range []struct {
		w       tray.Window
		section tray.WindowKind
		view    any
		title   string
	}{
		{tray.Window{Kind: tray.SetupWindow}, tray.SetupWindow, &ui.Setup{}, "Acme"},
		{tray.Window{Kind: tray.SettingsWindow}, tray.SettingsWindow, &ui.Settings{}, "Acme"},
		{tray.Window{Kind: tray.RoutinesWindow}, tray.RoutinesWindow, &ui.Routines{}, "Acme"},
		{tray.Window{Kind: tray.RoutineWindow, Routine: "standup"}, tray.RoutinesWindow, &ui.Routine{}, "standup — Acme"},
		{tray.Window{Kind: tray.HooksWindow}, tray.HooksWindow, &ui.Hooks{}, "Acme"},
		{tray.Window{Kind: tray.HookWindow, Routine: "open-meet"}, tray.HooksWindow, &ui.Hook{}, "open-meet — Acme"},
		{tray.Window{Kind: tray.StreamWindow, Routine: "cal"}, tray.HooksWindow, &ui.Stream{}, "cal — Acme"},
		{tray.Window{Kind: tray.NotificationsWindow}, tray.NotificationsWindow, &ui.Notifications{}, "Acme"},
		{tray.Window{Kind: tray.UpdatesWindow}, tray.UpdatesWindow, &ui.Updates{}, "Acme"},
		{tray.Window{Kind: tray.TemplateUpdatesWindow}, tray.TemplateUpdatesWindow, &ui.TemplateUpdates{}, "Acme"},
	} {
		s.Show(c.w)
		if fmt.Sprintf("%T", s.Shown()) != fmt.Sprintf("%T", c.view) || s.State().Section() != c.section || w.Title() != c.title {
			t.Errorf("%+v: %T in %s titled %q", c.w, s.Shown(), s.State().Section(), w.Title())
		}
	}
}

func arrows(t *testing.T, s *Shell) (back, forward *widget.Button) {
	t.Helper()
	if len(s.bar.Objects) != 2 {
		t.Fatalf("the bar has %d objects", len(s.bar.Objects))
	}
	return s.bar.Objects[0].(*widget.Button), s.bar.Objects[1].(*widget.Button)
}

func TestBackGoesToTheList(t *testing.T) {
	s, w, ran := newShell(t)
	s.Show(tray.Window{Kind: tray.RoutineWindow, Routine: "standup"})
	back, forward := arrows(t, s)
	if back.Disabled() || !forward.Disabled() || !slices.Contains(ran(), "routines list --json") {
		t.Fatalf("no Back, or the list unread: %q", ran())
	}
	list := s.views[nav.Destination{Kind: tray.RoutinesWindow}]
	test.Tap(back)
	if s.Shown() != list || s.State().CanGoBack() || w.Title() != "Acme" {
		t.Fatalf("showing %T", s.Shown())
	}
	back, forward = arrows(t, s)
	if !back.Disabled() || forward.Disabled() {
		t.Fatal("Back and Forward not where the window is")
	}
	test.Tap(forward)
	if _, ok := s.Shown().(*ui.Routine); !ok || w.Title() != "standup — Acme" {
		t.Fatalf("showing %T", s.Shown())
	}
}

func TestTheSidebarChoosesASection(t *testing.T) {
	s, _, _ := newShell(t)
	s.Show(tray.Window{Kind: tray.RoutineWindow, Routine: "standup"})
	side := buttons(s.sidebar)
	var names []string
	for _, b := range s.sidebar.Objects {
		if b, ok := b.(*widget.Button); ok {
			names = append(names, b.Text)
		}
	}
	if want := []string{"Routines", "Hooks", "Notifications", "Setup", "Settings", "Updates"}; !slices.Equal(names, want) {
		t.Fatalf("the sidebar: %q", names)
	}
	test.Tap(side["Notifications"])
	if _, ok := s.Shown().(*ui.Notifications); !ok || len(s.State().Path()) > 0 || backTitle(s.State()) != "standup" {
		t.Fatalf("%T", s.Shown())
	}
	if buttons(s.sidebar)["Notifications"].Importance != widget.HighImportance {
		t.Fatal("not marked")
	}
}

func TestTheSidebarSaysWhatWaits(t *testing.T) {
	s, _, _ := newShell(t)
	s.Show(tray.Window{Kind: tray.SettingsWindow})
	s.Update(&contract.RunStatus{SetupLeft: []string{"backend"}, Waiting: []contract.RunStatusWaiting{{ID: "a"}, {ID: "b"}}})
	s.UpdateStatus(&contract.UpdateStatus{UpdateAvailable: true})
	got := texts(s.sidebar)
	for _, want := range []string{"2", "1 to do", "New"} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
}

func TestTemplateUpdatesClosesBackToWhereTheWindowWas(t *testing.T) {
	s, w, _ := newShell(t)
	s.Show(tray.Window{Kind: tray.HookWindow, Routine: "open-meet"})
	s.Show(tray.Window{Kind: tray.TemplateUpdatesWindow})
	if slices.Contains(nav.Sections, tray.TemplateUpdatesWindow) {
		t.Error("Template Updates is a sidebar section")
	}
	if _, ok := buttons(s.sidebar)["Template Updates"]; ok {
		t.Error("Template Updates is in the sidebar")
	}
	u, ok := s.Shown().(*ui.TemplateUpdates)
	if !ok {
		t.Fatalf("showing %T", s.Shown())
	}
	u.NotNow()
	if s.State().Shown() != (nav.Destination{Kind: tray.HookWindow, Name: "open-meet"}) || w.Title() != "open-meet — Acme" {
		t.Fatalf("back on %+v", s.State().Shown())
	}

	s, w, _ = newShell(t)
	closed := false
	w.SetOnClosed(func() { closed = true })
	s.Show(tray.Window{Kind: tray.TemplateUpdatesWindow})
	s.Shown().(*ui.TemplateUpdates).NotNow()
	if !closed {
		t.Error("the window opened for it didn't close")
	}
}

func TestNotificationClicksOpenTheirScreens(t *testing.T) {
	for click, want := range map[contract.ClickOutput]tray.Window{
		{Action: "show-run", Routine: "standup", Run: "standup/r1"}:            {Kind: tray.RoutineWindow, Routine: "standup", Run: "standup/r1"},
		{Action: "show-run", Routine: "open-meet", Hook: true, Run: "open/r2"}: {Kind: tray.HookWindow, Routine: "open-meet", Run: "open/r2"},
		{Action: "show-stream", Stream: "keys"}:                                {Kind: tray.StreamWindow, Routine: "keys"},
		{Action: "show-setup"}:                                                 {Kind: tray.SetupWindow},
	} {
		if got := ClickWindow(click); got != want {
			t.Errorf("%+v: %+v, want %+v", click, got, want)
		}
	}
	s, _, _ := newShell(t)
	s.Show(tray.Window{Kind: tray.NotificationsWindow})
	s.Push(ClickWindow(contract.ClickOutput{Action: "show-run", Routine: "standup", Run: "standup/r1"}))
	if _, ok := s.Shown().(*ui.Routine); !ok || s.State().Section() != tray.NotificationsWindow || backTitle(s.State()) != "Notifications" {
		t.Fatalf("%T in %s, back to %q", s.Shown(), s.State().Section(), backTitle(s.State()))
	}
}

func TestBackAfterTurningOnShowsTheListOn(t *testing.T) {
	timeout := ui.PendingTimeout
	ui.PendingTimeout = 0
	t.Cleanup(func() { ui.PendingTimeout = timeout })
	dir := t.TempDir()
	row := func(on bool) string {
		action := "turn-on"
		if on {
			action = "pause"
		}
		return fmt.Sprintf(`{"name": "digest", "actions": ["run", %q], "enabled": %t, "trusted": true, "scheduleText": "Daily"}`, action, on)
	}
	for name, body := range map[string]string{"off-list": "[" + row(false) + "]", "on-list": "[" + row(true) + "]",
		"off-show": row(false), "on-show": row(true), "state": "off"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := fmt.Sprintf(`#!/bin/sh
d='%s'
case "$*" in
  'routines trust digest --yes --resume --json') echo on > "$d/state"; echo '{}' ;;
  'routines list --json') cat "$d/$(cat "$d/state")-list" ;;
  'routines show digest --json') cat "$d/$(cat "$d/state")-show" ;;
  *) echo '{}' ;;
esac
`, dir)
	path := filepath.Join(dir, "acme-auto")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	w := test.NewTempApp(t).NewWindow("Acme")
	s := New(cli.CLI{Path: path, Command: "acme-auto"}, w, now, "Acme")
	w.SetContent(s.Content())
	shown := func(text string) *widget.Button {
		for _, o := range test.LaidOutObjects(s.Shown().Content()) {
			if b, ok := o.(*widget.Button); ok && b.Text == text {
				return b
			}
		}
		return nil
	}
	s.Show(tray.Window{Kind: tray.RoutinesWindow})
	if shown("Turn On") == nil {
		t.Fatal("the list has no Turn On for a routine that's off")
	}
	s.Push(tray.Window{Kind: tray.RoutineWindow, Routine: "digest"})
	turnOn := shown("Turn On")
	if turnOn == nil {
		t.Fatal("no Turn On on its screen")
	}
	test.Tap(turnOn)
	if shown("Pause") == nil {
		t.Fatal("its screen doesn't show it on")
	}
	s.keys()[fyne.KeyLeft]()
	if _, ok := s.Shown().(*ui.Routines); !ok {
		t.Fatalf("showing %T", s.Shown())
	}
	if shown("Turn On") != nil {
		t.Fatal("Back shows the list's Turn On from before it was turned on")
	}
}

func backTitle(s nav.State) string {
	if !s.CanGoBack() {
		return ""
	}
	s.Back()
	return s.Shown().Title()
}
