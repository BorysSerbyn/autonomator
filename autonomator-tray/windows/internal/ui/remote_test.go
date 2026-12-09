package ui

import (
	"reflect"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

func TestSectionsPutMineFirstThenEachRemote(t *testing.T) {
	rows := []cli.RoutineInfo{
		{Name: "homelab:backup", Remote: "homelab", RemoteState: "unreachable"},
		{Name: "standup"},
		{Name: "nas:sync", Remote: "nas", RemoteState: "connected"},
		{Name: "homelab:digest", Remote: "homelab", RemoteState: "unreachable"},
	}
	var got [][]string
	for _, s := range sections(rows, func(r cli.RoutineInfo) (string, string) { return r.Remote, r.RemoteState }) {
		group := []string{s.remote, s.state}
		for _, r := range s.rows {
			group = append(group, r.Name)
		}
		got = append(got, group)
	}
	want := [][]string{{"", "", "standup"}, {"homelab", "unreachable", "homelab:backup", "homelab:digest"}, {"nas", "connected", "nas:sync"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%q", got)
	}
	if mine := sections([]cli.RoutineInfo{}, func(cli.RoutineInfo) (string, string) { return "", "" }); len(mine) != 1 {
		t.Fatalf("%d sections with no rows", len(mine))
	}
}

const remoteRoutines = `[{"name":"standup","path":"p","servers":[],"tools":[],"enabled":true,"builtinTools":[],"trusted":true},
 {"name":"homelab:backup","path":"p","servers":[],"tools":[],"enabled":false,"builtinTools":[],"trusted":false,"turnOn":true,
  "remote":"homelab","remoteState":"unreachable"}]`

func remoteStatus(rowsRevision int) *cli.RunStatus {
	seen := time.Date(2026, 11, 21, 11, 0, 0, 0, time.UTC)
	until := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	return &cli.RunStatus{SchemaVersion: 2, ValidUntil: &until, Health: "error",
		Remotes: []cli.RemoteStatus{{Name: "homelab", State: "unreachable", Health: "error", LastSeen: &seen, RowsRevision: rowsRevision}}}
}

func TestRemoteRoutinesHaveTheirOwnSection(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"routines list --json": remoteRoutines})
	var opened []string
	r := NewRoutines(f.CLI, now, func(n string) { opened = append(opened, n) }, func(string) {})
	r.now = noon
	r.Update(remoteStatus(1))
	c := r.Content()
	mustShow(t, c, "standup", "homelab · unreachable · last seen", "homelab:backup")
	if len(buttons(c, "Turn On…")) != 0 {
		t.Fatal("a remote routine offers Turn On…")
	}
	test.Tap(all[*linkRow](c)[1])
	if len(opened) != 1 || opened[0] != "homelab:backup" {
		t.Fatalf("opened %q", opened)
	}
	r.Update(remoteStatus(1))
	r.Update(remoteStatus(2))
	if n := f.count("routines list --json"); n != 2 {
		t.Fatalf("read %d times", n)
	}
}

// A row's dot pulses while it runs: mine as run status says, a remote's as
// its row says.
func TestARunningRowsDotPulses(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"routines list --json": `[{"name":"standup","path":"p","servers":[],"tools":[],"enabled":true,"builtinTools":[],"trusted":true},
 {"name":"digest","path":"p","servers":[],"tools":[],"enabled":true,"builtinTools":[],"trusted":true},
 {"name":"homelab:backup","path":"p","servers":[],"tools":[],"enabled":true,"builtinTools":[],"trusted":true,"running":true,"remote":"homelab","remoteState":"connected"}]`})
	r := NewRoutines(f.CLI, now, func(string) {}, func(string) {})
	r.now = noon
	s := remoteStatus(1)
	s.Routines = []cli.RoutineStatus{{Name: "standup", Health: "ok", Running: true}, {Name: "digest", Health: "ok"}}
	r.Update(s)
	if n := len(all[*pulsingDot](r.Content())); n != 2 {
		t.Fatalf("%d pulsing dots, want standup's and homelab:backup's", n)
	}
	s = remoteStatus(1)
	s.Routines = []cli.RoutineStatus{{Name: "standup", Health: "ok"}, {Name: "digest", Health: "ok"}}
	r.Update(s)
	if n := len(all[*pulsingDot](r.Content())); n != 1 {
		t.Fatalf("%d pulsing dots after standup's run ended, want homelab:backup's", n)
	}
}

func TestARemoteRoutineOffersWhatItsActionsSay(t *testing.T) {
	r, f, _ := newRoutineFor(t, "homelab:backup", map[string]string{"routines show homelab:backup --json": `{"name":"homelab:backup",
	 "path":"p","servers":[],"tools":[],"enabled":true,"builtinTools":[],"trusted":true,"source":"","remote":"homelab","remoteState":"connected",
	 "health":"error","summary":"backup failed","actions":["run","dry-run","stop","pause","logs"],"lastRun":{"id":"homelab:r1","outcome":"running"}}`})
	c := r.Content()
	mustShow(t, c, "Done on homelab", "backup failed")
	for _, off := range []string{"Delete…", "Report a Bug…", "Memories", "Settings"} {
		if !button(t, c, off).Disabled() {
			t.Errorf("%s is offered", off)
		}
	}
	for _, on := range []string{"Stop", "Pause", "Export Logs…"} {
		if button(t, c, on).Disabled() {
			t.Errorf("%s isn't offered", on)
		}
	}
	for _, cmd := range []string{"settings list --routine homelab:backup --json", "memory list --routine homelab:backup --json"} {
		if f.count(cmd) != 0 {
			t.Errorf("ran %q", cmd)
		}
	}
	test.Tap(button(t, c, "Stop"))
	f.mustHaveRun(t, "stop homelab:backup --json")
}

func TestARowWithNoActionsOffersNothing(t *testing.T) {
	r, _, _ := newRoutineFor(t, "homelab:backup", map[string]string{"routines show homelab:backup --json": `{"name":"homelab:backup",
	 "path":"p","servers":[],"tools":[],"enabled":false,"builtinTools":[],"trusted":true,"source":"","remote":"homelab","remoteState":"unreachable"}`})
	c := r.Content()
	for _, off := range []string{"Run Now", "Dry Run", "Pause", "Delete…", "Export Logs…", "Report a Bug…", "Memories", "Settings"} {
		if !button(t, c, off).Disabled() {
			t.Errorf("%s is offered", off)
		}
	}
}

func TestARemoteRowsHealthAndSummaryAreItsOwn(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"routines list --json": `[{"name":"homelab:backup","path":"p","servers":[],"tools":[],
	 "enabled":true,"builtinTools":[],"trusted":true,"remote":"homelab","remoteState":"connected","health":"error","summary":"backup failed"}]`})
	r := NewRoutines(f.CLI, now, func(string) {}, func(string) {})
	r.now = noon
	r.Update(remoteStatus(1))
	mustShow(t, r.Content(), "homelab:backup", "backup failed")
}

func TestARemoteWatcherOpensWithItsControlsDoneThere(t *testing.T) {
	var opened []string
	f := newFakeCLI(t, map[string]string{"hooks list --json": "[]", "watchers list --json": `[{"name":"homelab:inbox","path":"p",
	 "mode":"poll","executable":"e","args":[],"secrets":[],"enabled":true,"trusted":true,"hooks":[],"remote":"homelab","remoteState":"connected"}]`})
	h := NewHooks(f.CLI, now, func(string) {}, func(string) {}, func(n string) { opened = append(opened, n) })
	h.Load()
	mustShow(t, h.Content(), "homelab · connected", "homelab:inbox")
	test.Tap(all[*linkRow](h.Content())[0])
	if len(opened) != 1 || opened[0] != "homelab:inbox" {
		t.Fatalf("opened %q", opened)
	}
	w := NewWatcher(f.CLI, window(t), now, "homelab:inbox", func() {}, func(string) {})
	w.detail = &cli.WatcherDetail{WatcherInfo: cli.WatcherInfo{Name: "homelab:inbox", Enabled: true, Trusted: true, Remote: "homelab"}}
	w.refresh()
	mustShow(t, w.Content(), "Done on homelab")
	if !button(t, w.Content(), "Pause").Disabled() || !button(t, w.Content(), "Delete…").Disabled() {
		t.Fatal("a remote watcher's controls are offered")
	}
}

func TestSettingsListsAddsChecksAndRemovesRemotes(t *testing.T) {
	s, f := newSettingsFor(t, map[string]string{
		"remotes list --json": `[{"name":"homelab","destination":"me@homelab","command":"autono","state":"connected","version":"6.0.0",
		 "since":"2026-11-21T11:00:00Z"}]`,
		"remotes add nas me@nas --command /opt/autono --json": `{"name":"nas","destination":"me@nas","command":"/opt/autono","state":"connected",
		 "authorizedKeys":"restrict,command=\"/opt/autono serve\" ssh-ed25519 KEY"}`,
		"settings list --scope app --json": "[]",
		"remotes check --json":             `{"remotes":[],"agentProblem":"no SSH agent"}`,
	})
	s.remotes.confirm = func(_, _, _ string, yes func()) { yes() }
	c := s.Content()
	mustShow(t, c, "Remotes", "homelab", "me@homelab · connected since", "6.0.0")
	s.remotes.name, s.remotes.destination, s.remotes.command = "nas", "me@nas", "/opt/autono"
	test.Tap(button(t, c, "Add"))
	mustShow(t, s.Content(), `restrict,command="/opt/autono serve" ssh-ed25519 KEY`)
	test.Tap(button(t, s.Content(), "Check"))
	mustShow(t, s.Content(), "no SSH agent", "No remotes.")
	s.remotes.list = []cli.RemoteInfo{{Name: "homelab"}}
	s.refresh()
	test.Tap(button(t, s.Content(), "Remove…"))
	f.mustHaveRun(t, "remotes remove homelab")
}

func TestARemotesNotificationIsLabelled(t *testing.T) {
	f := newFakeCLI(t, map[string]string{list: `[{"id":"homelab:n1","at":"2026-11-21T08:00:00Z","kind":"failure","source":"system",
	 "title":"backup failed","waiting":false,"remote":"homelab"}]`})
	n := NewNotifications(f.CLI, now, func(cli.ClickOutput) {})
	n.Load()
	mustShow(t, n.Content(), "homelab", "backup failed")
	test.Tap(all[*linkRow](n.Content())[0])
	f.mustHaveRun(t, "notifications open homelab:n1 --json")
}

func TestARemoteRoutineNeverStartsTurnOn(t *testing.T) {
	r, f, _ := newRoutineFor(t, "homelab:backup", map[string]string{"routines show homelab:backup --json": `{"name":"homelab:backup",
	 "path":"p","servers":[],"tools":[],"enabled":false,"builtinTools":[],"trusted":false,"turnOn":true,"source":"","remote":"homelab",
	 "remoteState":"connected"}`})
	r.Review()
	if r.turnOn.showing || f.count("routines trust homelab:backup --check --json") != 0 || len(buttons(r.Content(), "Turn On…")) != 0 {
		t.Fatal("a remote routine started Turn On")
	}
}

func TestAFailedRemovalSaysWhy(t *testing.T) {
	s, f := newSettingsFor(t, map[string]string{
		"remotes list --json":              `[{"name":"homelab","destination":"me@homelab","command":"autono","state":"connected"}]`,
		"settings list --scope app --json": "[]",
		"remotes remove homelab":           "!the config file is locked",
	})
	s.remotes.confirm = func(_, _, _ string, yes func()) { yes() }
	test.Tap(button(t, s.Content(), "Remove…"))
	mustShow(t, s.Content(), "the config file is locked", "homelab")
	if n := f.count("remotes list --json"); n != 1 {
		t.Fatalf("read the remotes %d times", n)
	}
}

func TestARemoteHeaderWithoutAStateSaysOnlyItsName(t *testing.T) {
	mustShow(t, remoteHeader(nil, "homelab", "", noon()), "homelab")
	if hasText(remoteHeader(nil, "homelab", "", noon()), "homelab · ") {
		t.Fatal("a trailing separator")
	}
}

func TestAWatchersTurnOnWaitsForItsReview(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"watchers show inbox --json": "@watcher-inbox.json",
		"watchers trust inbox --check --json": "!the executable can't be read"})
	w := NewWatcher(f.CLI, window(t), now, "inbox", func() {}, func(string) {})
	w.Load()
	mustShow(t, w.Content(), "the executable can't be read", "Turn On… trusts it alone")
	if !button(t, w.Content(), "Turn On…").Disabled() {
		t.Fatal("Turn On… before its review")
	}
}
