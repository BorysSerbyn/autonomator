package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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

func never(time.Duration, func()) {}

func empty(_ context.Context, on func([]byte), args ...string) func([]byte) {
	if slices.Contains(args, "list") {
		on([]byte("[]"))
	} else {
		on([]byte("{}"))
	}
	return nil
}

const appWords = `{"sections":[{"name":"automations","title":"Automations","subtitle":"What runs.","staleTitle":"Not responding"},{"name":"streams","title":"Streams"}]}`

func fakeCLI(t *testing.T) (cli.CLI, func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := fmt.Sprintf("#!/bin/sh\necho \"$*\" >> '%s'\ncase \"$*\" in 'paths --json') cat '%s/words' || exit 1 ;; 'automations show '*) echo '{\"name\":\"standup\",\"actions\":[{\"name\":\"turn-on\",\"label\":\"Turn On…\",\"review\":true}]}' ;; *' list '*) echo '[]' ;; *) echo '{}' ;; esac\n", log, dir)
	if err := os.WriteFile(filepath.Join(dir, "words"), []byte(appWords), 0o600); err != nil {
		t.Fatal(err)
	}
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
	s := New(c, w, now, never, empty, "Acme", nil)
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
		{tray.Window{Kind: tray.AutomationsWindow}, tray.AutomationsWindow, &ui.Hooks{}, "Acme"},
		{tray.Window{Kind: tray.AutomationWindow, Name: "standup"}, tray.AutomationsWindow, &ui.Hook{}, "standup — Acme"},
		{tray.Window{Kind: tray.AutomationsWindow}, tray.AutomationsWindow, &ui.Hooks{}, "Acme"},
		{tray.Window{Kind: tray.AutomationWindow, Name: "open-meet"}, tray.AutomationsWindow, &ui.Hook{}, "open-meet — Acme"},
		{tray.Window{Kind: tray.StreamWindow, Name: "cal"}, tray.AutomationsWindow, &ui.Stream{}, "cal — Acme"},
		{tray.Window{Kind: tray.NotificationsWindow}, tray.NotificationsWindow, &ui.Notifications{}, "Acme"},
		{tray.Window{Kind: tray.UpdatesWindow}, tray.UpdatesWindow, &ui.Updates{}, "Acme"},
		{tray.Window{Kind: tray.TemplateUpdatesWindow}, tray.TemplateUpdatesWindow, &ui.TemplateUpdates{}, "Acme"},
	} {
		s.Show(c.w)
		if fmt.Sprintf("%T", s.Shown()) != fmt.Sprintf("%T", c.view) || s.State().Section().Kind != c.section || w.Title() != c.title {
			t.Errorf("%+v: %T in %s titled %q", c.w, s.Shown(), s.State().Section(), w.Title())
		}
	}
}

func arrows(t *testing.T, s *Shell) (back, forward *widget.Button) {
	t.Helper()
	if len(s.bar.Objects) < 2 {
		t.Fatalf("the bar has %d objects", len(s.bar.Objects))
	}
	return s.bar.Objects[0].(*widget.Button), s.bar.Objects[1].(*widget.Button)
}

func TestBackGoesToTheList(t *testing.T) {
	s, w, _ := newShell(t)
	s.Update(nil)
	s.Show(tray.Window{Kind: tray.AutomationWindow, Name: "standup"})
	back, forward := arrows(t, s)
	if back.Disabled() || !forward.Disabled() {
		t.Fatal("no Back")
	}
	list := s.pages[nav.Destination{Kind: tray.AutomationsWindow}].View
	test.Tap(back)
	if s.Shown() != list || s.State().CanGoBack() || w.Title() != "Acme" {
		t.Fatalf("showing %T", s.Shown())
	}
	back, forward = arrows(t, s)
	if !back.Disabled() || forward.Disabled() {
		t.Fatal("Back and Forward not where the window is")
	}
	test.Tap(forward)
	if _, ok := s.Shown().(*ui.Hook); !ok || w.Title() != "standup — Acme" {
		t.Fatalf("showing %T", s.Shown())
	}
}

func TestTheGraphOpensFromTheAutomationsBar(t *testing.T) {
	s, w, _ := newShell(t)
	s.Update(nil)
	s.UpdateRows([]contract.HookView{})
	var asked []string
	var follows []context.Context
	s.follow = func(ctx context.Context, on func([]byte), args ...string) func([]byte) {
		if args[0] != "status" {
			return empty(ctx, on, args...)
		}
		asked, follows = append(asked, strings.Join(args, " ")), append(follows, ctx)
		on([]byte(`{"schemaVersion":5,"nodes":[{"key":"core","status":{"health":"ok"}}],"graph":{"views":[{"detail":"graph","title":"Relies on"},{"detail":"loops","title":"Control loops"}]}}`))
		return nil
	}
	s.Show(tray.Window{Kind: tray.AutomationWindow, Name: "standup"})
	if len(s.bar.Objects) != 2 {
		t.Fatalf("an automation's bar has %d objects", len(s.bar.Objects))
	}
	s.Select(nav.Destination{Kind: tray.AutomationsWindow})
	graph, ok := s.bar.Objects[len(s.bar.Objects)-1].(*widget.Button)
	if !ok || graph.Icon != ui.GraphIcon {
		t.Fatalf("no graph button at the end of the automations' bar: %+v", s.bar.Objects)
	}
	test.Tap(graph)
	if _, ok := s.Shown().(*ui.Graph); !ok || s.State().Section().Kind != tray.AutomationsWindow || w.Title() != "Graph — Acme" {
		t.Fatalf("showing %T in %s titled %q", s.Shown(), s.State().Section(), w.Title())
	}
	if buttons(s.bar)["Control loops"] == nil {
		t.Fatal("the switch to the control loops isn't in the bar")
	}
	if !slices.Equal(asked, []string{"status --watch --detail graph"}) {
		t.Fatalf("the graph follows the status with %q", asked)
	}
	s.Push(tray.Window{Kind: tray.StreamWindow, Name: "cal"})
	if follows[0].Err() == nil {
		t.Fatal("the graph follows the status under a screen opened from it")
	}
	back, _ := arrows(t, s)
	test.Tap(back)
	if len(follows) != 2 || follows[1].Err() != nil {
		t.Fatal("the graph doesn't follow the status again once it shows")
	}
	back, _ = arrows(t, s)
	test.Tap(back)
	if follows[1].Err() == nil {
		t.Fatal("the graph follows the status after it's gone")
	}
	if _, kept := s.pages[nav.Destination{Kind: tray.GraphWindow}]; kept {
		t.Fatal("the graph is kept after going back from it")
	}
}

func TestTheSidebarChoosesASection(t *testing.T) {
	s, _, _ := newShell(t)
	s.Show(tray.Window{Kind: tray.AutomationWindow, Name: "standup"})
	side := buttons(s.sidebar)
	var names []string
	for _, b := range s.sidebar.Objects {
		if b, ok := b.(*widget.Button); ok {
			names = append(names, b.Text)
		}
	}
	if want := []string{"Automations", "Notifications", "Setup", "Settings", "Updates"}; !slices.Equal(names, want) {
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
	s.UpdateSetup(&contract.SetupOutput{Badge: "2 to do"})
	s.UpdateStatus(&contract.UpdateStatus{UpdateAvailable: true, Badge: "New"})
	got := texts(s.sidebar)
	for _, want := range []string{"2 to do", "New"} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
}

func TestARemotesProblemOpensTheRemotesUnfolded(t *testing.T) {
	s, _, _ := newShell(t)
	unfolded := func() bool { return slices.Contains(labels(s.body), "Check") }
	s.Show(tray.Window{Kind: tray.SettingsWindow})
	if unfolded() {
		t.Fatal("open before they're asked for")
	}
	s.Show(tray.Window{Kind: tray.SettingsWindow, Remotes: true})
	if !unfolded() {
		t.Fatalf("still folded: %q", labels(s.body))
	}
}

func TestTemplateUpdatesClosesBackToWhereTheWindowWas(t *testing.T) {
	s, w, _ := newShell(t)
	s.Show(tray.Window{Kind: tray.AutomationWindow, Name: "open-meet"})
	s.Show(tray.Window{Kind: tray.TemplateUpdatesWindow})
	if slices.Contains(nav.Sections, nav.Destination{Kind: tray.TemplateUpdatesWindow}) {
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
	if s.State().Shown() != (nav.Destination{Kind: tray.AutomationWindow, Name: "open-meet"}) || w.Title() != "open-meet — Acme" {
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
	s, _, _ := newShell(t)
	s.Show(tray.Window{Kind: tray.NotificationsWindow})
	s.Push(clicked(contract.ClickOutput{RunStatusTarget: contract.RunStatusTarget{Action: "show-run", Hook: "standup", Run: "standup/r1"}}))
	if _, ok := s.Shown().(*ui.Hook); !ok || s.State().Section().Kind != tray.NotificationsWindow || backTitle(s.State()) != "Notifications" {
		t.Fatalf("%T in %s, back to %q", s.Shown(), s.State().Section(), backTitle(s.State()))
	}
}

func TestBackAfterTurningOnShowsTheListOn(t *testing.T) {
	dir := t.TempDir()
	row := func(on bool) string {
		action := `{"name": "turn-on", "label": "Turn On", "command": ["routines", "trust", "digest", "--yes", "--resume"]}`
		if on {
			action = `{"name": "pause", "label": "Pause", "command": ["routines", "pause", "digest"]}`
		}
		return fmt.Sprintf(`{"name": "digest", "actions": [{"name": "run", "label": "Run Now", "command": ["run", "digest", "--detach"]}, %s], "enabled": %t, "trusted": true, "when": "Daily"}`, action, on)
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
  'automations show --json -- digest') cat "$d/$(cat "$d/state")-show" ;;
  *) echo '{}' ;;
esac
`, dir)
	path := filepath.Join(dir, "acme-auto")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	w := test.NewTempApp(t).NewWindow("Acme")
	s := New(cli.CLI{Path: path, Command: "acme-auto"}, w, now, never, empty, "Acme", nil)
	w.SetContent(s.Content())
	shown := func(text string) *widget.Button {
		for _, o := range test.LaidOutObjects(s.Shown().Content()) {
			if b, ok := o.(*widget.Button); ok && b.Text == text {
				return b
			}
		}
		return nil
	}
	watched := func() {
		state, _ := os.ReadFile(filepath.Join(dir, "state"))
		b, _ := os.ReadFile(filepath.Join(dir, strings.TrimSpace(string(state))+"-list"))
		var rows []contract.HookView
		if err := json.Unmarshal(b, &rows); err != nil {
			t.Fatal(err)
		}
		s.UpdateRows(rows)
	}
	watched()
	s.Show(tray.Window{Kind: tray.AutomationsWindow})
	if shown("Turn On") == nil {
		t.Fatal("the list has no Turn On for a routine that's off")
	}
	s.Push(tray.Window{Kind: tray.AutomationWindow, Name: "digest"})
	turnOn := shown("Turn On")
	if turnOn == nil {
		t.Fatal("no Turn On on its screen")
	}
	test.Tap(turnOn)
	watched()
	if shown("Pause") == nil {
		t.Fatal("its screen doesn't show it on")
	}
	s.keys()[fyne.KeyLeft]()
	if _, ok := s.Shown().(*ui.Hooks); !ok {
		t.Fatalf("showing %T", s.Shown())
	}
	if shown("Turn On") != nil {
		t.Fatal("Back shows the list's Turn On from before it was turned on")
	}
}

func labels(o fyne.CanvasObject) []string {
	var found []string
	for _, o := range test.LaidOutObjects(o) {
		switch l := o.(type) {
		case *widget.Label:
			found = append(found, l.Text)
		case *widget.RichText:
			found = append(found, l.String())
		}
	}
	return found
}

func TestTheAutomationsPageOpensTitledAndFollowsItsStreamsWhileItShows(t *testing.T) {
	s, _, _ := newShell(t)
	var followed []context.Context
	s.follow = func(ctx context.Context, _ func([]byte), args ...string) func([]byte) {
		if args[0] == "streams" {
			followed = append(followed, ctx)
		}
		return nil
	}
	following := func() bool { return followed[len(followed)-1].Err() == nil }
	s.Show(tray.Window{Kind: tray.AutomationsWindow})
	if got := labels(s.Shown().Content()); !slices.Contains(got, "Automations") || !slices.Contains(got, "What runs.") || slices.Contains(got, "Not responding") {
		t.Fatalf("before a status comes, the page says %q", got)
	}
	s.Update(&contract.RunStatus{Nodes: make([]contract.RunStatusNode, 1)})
	if len(followed) != 1 || !following() {
		t.Fatalf("the streams were followed %d times as the window opened", len(followed))
	}
	s.Select(nav.Destination{Kind: tray.SetupWindow})
	if following() {
		t.Fatal("the streams are followed under another page")
	}
	s.Select(nav.Destination{Kind: tray.AutomationsWindow})
	if len(followed) != 2 || !following() {
		t.Fatalf("the streams were followed %d times once the page was opened again", len(followed))
	}
}

func TestEveryAutomationsPageSaysTheStatusIsMissed(t *testing.T) {
	s, _, _ := newShell(t)
	s.Show(tray.Window{Kind: tray.NotificationsWindow})
	s.Update(nil)
	for range 2 {
		s.Select(nav.Destination{Kind: tray.AutomationsWindow})
		if got := labels(s.Shown().Content()); !slices.Contains(got, "Not responding") {
			t.Fatalf("with no status, the page says %q", got)
		}
		s.Select(nav.Destination{Kind: tray.NotificationsWindow})
	}
}

func TestWordsThatCouldntBeReadComeLater(t *testing.T) {
	c, _ := fakeCLI(t)
	words, away := filepath.Join(filepath.Dir(c.Path), "words"), filepath.Join(filepath.Dir(c.Path), "away")
	if err := os.Rename(words, away); err != nil {
		t.Fatal(err)
	}
	w := test.NewTempApp(t).NewWindow("Acme")
	s := New(c, w, now, never, empty, "Acme", nil)
	w.SetContent(s.Content())
	s.Show(tray.Window{Kind: tray.AutomationsWindow})
	if err := os.Rename(away, words); err != nil {
		t.Fatal(err)
	}
	s.Update(nil)
	if got := labels(s.Shown().Content()); !slices.Contains(got, "Automations") || !slices.Contains(got, "Streams") {
		t.Fatalf("the page still says %q", got)
	}
}

type slow struct {
	answers []func()
	timers  []func()
}

func (w *slow) async(work func() func()) { w.answers = append(w.answers, work()) }

func (w *slow) follow(ctx context.Context, on func([]byte), args ...string) func([]byte) {
	w.answers = append(w.answers, func() { empty(ctx, on, args...) })
	return nil
}

func (w *slow) after(_ time.Duration, do func()) { w.timers = append(w.timers, do) }

func (w *slow) answer(n int) {
	for range n {
		apply := w.answers[0]
		w.answers = w.answers[1:]
		apply()
	}
}

func (w *slow) wait() {
	timers := w.timers
	w.timers = nil
	for _, do := range timers {
		do()
	}
}

func slowShell(t *testing.T) (*Shell, *slow, func() string) {
	t.Helper()
	s, w, _ := newShell(t)
	s.Update(nil)
	s.UpdateRows([]contract.HookView{})
	s.Show(tray.Window{Kind: tray.AutomationsWindow})
	slowly := &slow{}
	s.async, s.after, s.follow = slowly.async, slowly.after, slowly.follow
	return s, slowly, func() string {
		var spinning int
		for _, o := range test.LaidOutObjects(w.Content()) {
			if _, ok := o.(*widget.Activity); ok {
				spinning++
			}
		}
		return fmt.Sprintf("%s, %d spinning", strings.Join(labels(s.body), "|"), spinning)
	}
}

func TestThePageBeforeStaysUntilTheNextHasAllItsAnswers(t *testing.T) {
	for _, section := range []tray.WindowKind{tray.SetupWindow, tray.SettingsWindow, tray.UpdatesWindow, tray.NotificationsWindow} {
		s, slowly, body := slowShell(t)
		before := body()
		s.Select(nav.Destination{Kind: section})
		if b := buttons(s.sidebar)[nav.Title(section)]; b.Importance != widget.HighImportance {
			t.Errorf("%s: a click isn't marked in the sidebar at once", section)
		}
		for len(slowly.answers) > 0 {
			if got := body(); got != before {
				t.Fatalf("%s: with %d answers to come, it shows %q", section, len(slowly.answers), got)
			}
			slowly.answer(1)
		}
		whole := body()
		if whole == before {
			t.Fatalf("%s: it still shows the page before", section)
		}
		slowly.wait()
		if got := body(); got != whole {
			t.Errorf("%s: it changed once whole, from %q to %q", section, whole, got)
		}
	}
}

func TestASlowPageIsASpinnerUntilItIsWholeAndNeverForAMoment(t *testing.T) {
	s, slowly, body := slowShell(t)
	s.Select(nav.Destination{Kind: tray.SetupWindow})
	slowly.wait()
	reading := body()
	if reading != ", 1 spinning" {
		t.Fatalf("a slow page shows %q", reading)
	}
	slowly.answer(1)
	if got := body(); got != reading {
		t.Fatalf("the spinner was gone in a moment, for %q", got)
	}
	slowly.wait()
	if got := body(); !strings.Contains(got, "Everything is set up.") {
		t.Fatalf("it shows %q", got)
	}
}

func TestWhatIsSlowerThanItsPageSaysItsBeingRead(t *testing.T) {
	s, slowly, body := slowShell(t)
	s.Select(nav.Destination{Kind: tray.SettingsWindow})
	usage := slices.Delete(slices.Clone(slowly.answers), 0, 1)[0]
	slowly.answers = slices.Delete(slowly.answers, 1, 2)
	slowly.answer(2)
	slowly.wait()
	if got := body(); !strings.Contains(got, "Start at login") || !strings.Contains(got, "Reading usage…") {
		t.Fatalf("the page waits for the usage: %q", got)
	}
	usage()
	if !strings.Contains(body(), "Reading usage…") {
		t.Fatal("it said that it's reading the usage for a moment only")
	}
	slowly.wait()
	if got := body(); strings.Contains(got, "Reading usage…") {
		t.Fatalf("the usage came, and it shows %q", got)
	}
}

func TestAPageLeftBeforeItIsWholeNeverShows(t *testing.T) {
	s, slowly, body := slowShell(t)
	before := body()
	s.Select(nav.Destination{Kind: tray.SetupWindow})
	setup := slowly.answers
	slowly.answers = nil
	s.Select(nav.Destination{Kind: tray.AutomationsWindow})
	for _, apply := range setup {
		apply()
	}
	slowly.wait()
	slowly.answer(len(slowly.answers))
	if got := body(); strings.Contains(got, "Setup") || !strings.Contains(got, "What runs.") {
		t.Fatalf("back where it was, which showed %q, it shows %q", before, got)
	}
}

func TestNoPageWaitsForRowsThatNeverCome(t *testing.T) {
	s, _, _ := newShell(t)
	slowly := &slow{}
	s.after = slowly.after
	s.Update(nil)
	s.UpdateRows(nil)
	s.Show(tray.Window{Kind: tray.AutomationsWindow})
	slowly.wait()
	if got := labels(s.body); !slices.Contains(got, "What runs.") || !slices.Contains(got, "Not responding") {
		t.Errorf("it shows %q", got)
	}
}

func TestThePageBeforeTakesNoMoreClicks(t *testing.T) {
	s, slowly, _ := slowShell(t)
	s.UpdateRows([]contract.HookView{{Name: "standup"}})
	c := s.win.Canvas()
	at := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o).AddXY(o.Size().Width/2, o.Size().Height/2)
	}
	var row fyne.Position
	for _, o := range test.LaidOutObjects(s.body) {
		if l, ok := o.(*widget.Label); ok && l.Text == "standup" {
			row = at(o)
		}
	}
	graph := at(buttons(s.bar)[""])
	graph.X = c.Size().Width - 20
	s.Select(nav.Destination{Kind: tray.SettingsWindow})
	test.TapCanvas(c, row)
	test.TapCanvas(c, graph)
	if len(s.State().Path()) > 0 {
		t.Fatalf("a click on the page before went to %v", s.State().Path())
	}
	slowly.answer(len(slowly.answers))
	s.Back()
	slowly.answer(len(slowly.answers))
	test.TapCanvas(c, row)
	if len(s.State().Path()) != 1 {
		t.Fatal("the click wasn't on the row")
	}
}

func TestAReviewOpensOverItsPage(t *testing.T) {
	s, slowly, body := slowShell(t)
	before := body()
	s.Show(tray.Window{Kind: tray.AutomationWindow, Name: "standup", Review: true})
	for body() == before {
		if s.win.Canvas().Overlays().Top() != nil {
			t.Fatal("it opened before its page")
		}
		slowly.answer(1)
	}
	if s.win.Canvas().Overlays().Top() == nil {
		t.Fatal("it didn't open")
	}
}

func backTitle(s nav.State) string {
	if !s.CanGoBack() {
		return ""
	}
	s.Back()
	return s.Shown().Title()
}

func TestNoPageWidensTheWindow(t *testing.T) {
	s, w, _ := newShell(t)
	s.Update(nil)
	s.UpdateRows([]contract.HookView{{Name: strings.Repeat("standup-", 200)}})
	s.Show(tray.Window{Kind: tray.AutomationsWindow})
	if got := w.Content().MinSize().Width; got > 960 {
		t.Errorf("a long name needs a window %v wide", got)
	}
}
