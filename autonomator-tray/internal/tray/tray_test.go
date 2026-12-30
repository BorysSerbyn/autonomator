package tray

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

func TestAPushedNotificationIsShown(t *testing.T) {
	f := newFakeCLI(t)
	f.answer("notifications list --watch --pending", strings.ReplaceAll(two, "\n", "")+"\n")
	f.marks("n1", "n2")
	tr, _, n, _ := newTray(t, f)
	running(t, tr)
	eventually(t, "the notifications", func() bool { return n.count() == 2 })
}

func TestAStatusShows(t *testing.T) {
	f := newFakeCLI(t)
	tr, v, _, _ := newTray(t, f)
	c := &clock{t: fresh}
	tr.now = c.now

	tr.Show(status(t, lineOK))
	frame, menu, icons, menus := v.last()
	if frame != (Frame{Light: Green}) || menu[1].Text != "All good" || icons != 1 || menus != 1 {
		t.Fatalf("%+v %+v %d %d", frame, menu, icons, menus)
	}
	c.set(stale)
	tr.render()
	frame, menu, _, _ = v.last()
	if frame != (Frame{Light: Red}) || menu[1].Text != "Not responding" {
		t.Fatalf("stale: %+v %+v", frame, menu[1])
	}
	tr.Show(nil)
	if frame, _, _, _ := v.last(); frame != (Frame{Light: Red}) {
		t.Fatalf("unreadable: %+v", frame)
	}
}

func TestBusyPulses(t *testing.T) {
	saved := PulseInterval
	PulseInterval = 5 * time.Millisecond
	t.Cleanup(func() { PulseInterval = saved })
	f := newFakeCLI(t)
	tr, v, _, _ := newTray(t, f)
	tr.now = func() time.Time { return fresh }

	tr.Show(status(t, lineBusy))
	eventually(t, "a dim frame and a bright one after it", func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		for i := 1; i < len(v.icons); i++ {
			if v.icons[i-1] == (Frame{Light: Green, Dim: true}) && v.icons[i] == (Frame{Light: Green}) {
				return true
			}
		}
		return false
	})
}

func TestChoosingMenuItems(t *testing.T) {
	f := newFakeCLI(t)
	tr, _, n, w := newTray(t, f)
	quit := make(chan struct{})
	tr.quit = func() { close(quit) }

	for _, win := range []Window{{Kind: SetupWindow}, {Kind: SettingsWindow}, {Kind: AutomationsWindow}, {Kind: AutomationWindow, Name: "standup"},
		{Kind: AutomationWindow, Name: "standup", Run: "r-42"}, {Kind: NotificationsWindow}} {
		tr.Choose(Action{Kind: ShowWindow, Window: win})
		if !w.has(win) {
			t.Fatalf("%+v not opened", win)
		}
	}
	tr.Choose(Action{Kind: Quit})
	<-quit
	if !f.hasRun("login-items stop --json") {
		t.Fatalf("Quit didn't stop the daemon: %q", f.ran())
	}

	w.err = errors.New("no window app at /opt/acme/bin/autonomator-windows")
	tr.Choose(Action{Kind: ShowWindow, Window: Window{Kind: SetupWindow}})
	id := n.find("Couldn't open the window")
	if id == 0 || !strings.Contains(n.note(id).Body, "no window app at /opt/acme/bin/autonomator-windows. `acme-auto` still works in a terminal.") {
		t.Fatalf("%+v", n.notes)
	}
}

func TestTheUpdatesItem(t *testing.T) {
	tr, v, _, w := newTray(t, newFakeCLI(t))
	shows := func(note string) {
		t.Helper()
		tr.ShowUpdates(&contract.UpdateStatus{Note: note})
		_, menu, _, _ := v.last()
		if !slices.ContainsFunc(menu, func(it MenuItem) bool {
			return it.Text == "Manage Updates… ("+note+")" && it.Action == Action{Kind: ShowWindow, Window: Window{Kind: UpdatesWindow}}
		}) {
			t.Fatalf("%s: %+v", note, menu)
		}
	}
	shows("v2.2.0 available")
	shows("Updating to v2.2.0…")
	tr.Choose(updatesItem(nil).Action)
	if !w.has(Window{Kind: UpdatesWindow}) {
		t.Fatalf("opened %+v", w.opened)
	}
}

func TestQuitStopsTheDaemonThenQuits(t *testing.T) {
	f := newFakeCLI(t)
	tr, _, n, _ := newTray(t, f)
	f.fail("login-items stop --json", "launchctl bootout failed")
	quit := make(chan struct{})
	tr.quit = func() {
		if !f.hasRun("login-items stop --json") {
			t.Error("quit before stopping the daemon")
		}
		close(quit)
	}
	tr.Choose(Action{Kind: Quit})
	<-quit
	id := n.find("Couldn't stop the daemon")
	if id == 0 || n.note(id).Body != "launchctl bootout failed" {
		t.Fatalf("%+v", n.notes)
	}
}

func TestRunStartsTheDaemon(t *testing.T) {
	f := newFakeCLI(t)
	tr, _, _, _ := newTray(t, f)
	running(t, tr)
	eventually(t, "login-items start", func() bool { return f.hasRun("login-items start --json") })
}

func TestRunOffersTemplateUpdates(t *testing.T) {
	for _, c := range []struct {
		answer string
	}{
		{`[{"name":"standup","kind":"routine","template":"projects/acme/standup","installedVersion":"1","version":"2","edited":"no"}]`},
	} {
		f := newFakeCLI(t)
		f.answer("templates outdated --json", c.answer)
		tr, _, _, w := newTray(t, f)
		running(t, tr)
		eventually(t, "templates outdated", func() bool { return f.hasRun("templates outdated --json") })
		eventually(t, "Template Updates", func() bool { return w.has(Window{Kind: TemplateUpdatesWindow}) })
	}
}

func TestOpeningTheAppOpensWhatSetupSays(t *testing.T) {
	f := newFakeCLI(t)
	tr, _, _, w := newTray(t, f)
	f.answer("setup --json", `{"problems":[{"action":"show-setup","text":"Turn on standup…","health":"error","setup":true,"actions":[]}],"open":{"action":"show-setup"}}`)
	tr.OpenApp()
	if !f.hasRun("login-items start --json") || !w.has(Window{Kind: SetupWindow}) {
		t.Fatalf("%q %+v", f.ran(), w.opened)
	}
	f.answer("setup --json", `{"problems":[],"open":{"action":"show-app"}}`)
	tr.OpenApp()
	if !w.has(Window{Kind: AutomationsWindow}) {
		t.Fatalf("%+v", w.opened)
	}
	w.opened = nil
	f.fail("setup --json", "no daemon")
	f.fail("login-items start --json", "no systemd user session")
	tr.OpenApp()
	if !w.has(Window{Kind: AutomationsWindow}) {
		t.Fatalf("%+v", w.opened)
	}
}

func TestTheAppsOwnPagesInTheMenu(t *testing.T) {
	f := newFakeCLI(t)
	f.answer("paths --json", `{"sections":[],"pages":[{"id":"today","title":"Today","icon":"clock","menu":true},{"id":"team","title":"Team","icon":"person"}]}`)
	f.answer("setup --json", `{"problems":[],"open":{"action":"show-page","page":"today"}}`)
	tr, v, _, w := newTray(t, f)
	running(t, tr)
	today := Window{Kind: PageWindow, Name: "today"}
	eventually(t, "the page's row, just above Automations", func() bool {
		_, menu, _, _ := v.last()
		i := slices.IndexFunc(menu, func(it MenuItem) bool { return it.Text == "Today" })
		return i > 0 && menu[i].Action == Action{Kind: ShowWindow, Window: today} && menu[i+1].Text == "Automations"
	})
	_, menu, _, _ := v.last()
	for _, it := range menu {
		if it.Text == "Team" {
			t.Fatal("a page that asked for no row has one")
		}
		if it.Text == "Automations" && it.Submenu[0].Action != (Action{Kind: ShowWindow, Window: Window{Kind: AutomationsWindow}}) {
			t.Fatalf("All Automations… opens %+v", it.Submenu[0].Action)
		}
	}
	tr.OpenApp()
	if !w.has(today) {
		t.Fatalf("opening the app opened %+v", w.opened)
	}
	until := time.Now()
	tr.Show(&contract.RunStatus{ValidUntil: &until, Nodes: make([]contract.RunStatusNode, 1)})
	if _, menu, _, _ := v.last(); slices.ContainsFunc(menu, func(it MenuItem) bool { return it.Text == "Today" }) {
		t.Fatal("a page that was uninstalled keeps its row")
	}
}
