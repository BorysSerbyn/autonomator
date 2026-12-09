package tray

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

// Lines as `status --watch` prints them.
const (
	lineOK = `{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"ok","busy":false,` +
		`"summary":"All good","routines":[{"name":"weekly_report","enabled":true,"health":"ok","summary":"Next: tomorrow 09:20"},` +
		`{"name":"standup","enabled":false,"health":"none","summary":"Paused"}]}`
	lineBusy = `{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"ok","busy":true,` +
		`"summary":"Running standup","routines":[]}`
	lineError = `{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"error","busy":true,` +
		`"setupLeft":["Choose the model backend"],"routines":[{"name":"standup","enabled":true,"health":"error","summary":"standup failed"}],` +
		`"reasons":[{"routine":"standup","text":"standup needs a sign-in","detail":"tracker: token expired","run":"r-42","failed":true},` +
		`{"text":"Finish Setup (1 to do)…","setup":true}]}`
	lineNone = `{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"none","busy":false,` +
		`"summary":"No routines enabled","routines":[]}`
	// lineHooks has hooks beside the routines, reasons about them, and one
	// about the watcher they listen to.
	lineHooks = `{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"error","busy":false,` +
		`"routines":[{"name":"standup","enabled":true,"health":"ok","summary":"Next: tomorrow 09:20"}],` +
		`"hooks":[{"name":"brief","enabled":false,"health":"none","summary":"Paused"},` +
		`{"name":"open-meet","enabled":true,"health":"error","summary":"open-meet can't run"}],` +
		`"reasons":[{"routine":"open-meet","hook":true,"text":"open-meet can't run","detail":"it isn't trusted"},` +
		`{"routine":"brief","hook":true,"text":"brief failed","run":"brief/r1","failed":true},` +
		`{"watcher":"cal","text":"cal is failing: no network (open-meet and brief listen to it)"},` +
		`{"routine":"standup","text":"standup can't be scheduled","detail":"it isn't trusted"},` +
		`{"text":"Needs acknowledgement","detail":"a\nb","acknowledge":true}],` +
		`"waiting":[{"id":"n1","title":"a"},{"id":"n2","title":"b"}]}`
	// lineAttention: all that's wrong is a notification needing
	// acknowledgement: yellow.
	lineAttention = `{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"attention","busy":false,` +
		`"routines":[],"reasons":[{"text":"Needs acknowledgement","detail":"a","acknowledge":true}],"waiting":[{"id":"n1","title":"a"}]}`
	lineGaps = `{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"attention","busy":false,` +
		`"routines":[{"name":"timesheet","enabled":true,"health":"attention","summary":"3 runs to catch up","gaps":3}],` +
		`"reasons":[{"routine":"timesheet","text":"timesheet: 3 runs to catch up, the oldest Mon 1 Dec 09:00","gaps":true},` +
		`{"routine":"homelab:tell","hook":true,"remote":"homelab","text":"homelab: tell: 1 run to catch up","gaps":true}]}`
	lineRemotes = `{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"error","busy":false,` +
		`"routines":[],"reasons":[{"routine":"standup","text":"standup failed","run":"r1","failed":true},` +
		`{"remote":"homelab","routine":"homelab:backup","text":"homelab: backup failed","run":"homelab:r2","failed":true},` +
		`{"remote":"homelab","hook":true,"routine":"homelab:tell","text":"homelab: tell can't run"},` +
		`{"remote":"nas","text":"nas can't be reached (since 2 minutes ago)"}],` +
		`"remotes":[{"name":"homelab","state":"connected","since":"2026-11-17T08:00:00Z","schedulerAlive":true,"health":"error","rowsRevision":3,"notificationsRevision":1},` +
		`{"name":"nas","state":"unreachable","since":"2026-11-17T08:03:00Z","schedulerAlive":false,"health":"error","rowsRevision":0,"notificationsRevision":0}]}`
	// lineNoHeartbeat has no validUntil: the scheduler never said it's up.
	lineNoHeartbeat = `{"schemaVersion":2,"updatedAt":"2026-11-17T08:05:00Z","health":"ok","busy":true,"routines":[]}`
)

var (
	fresh = time.Date(2026, 11, 17, 8, 5, 30, 0, time.UTC)
	// stale is past every line's validUntil.
	stale = time.Date(2026, 11, 17, 8, 6, 1, 0, time.UTC)
)

func status(t *testing.T, line string) *cli.RunStatus {
	t.Helper()
	s := cli.ParseStatus([]byte(line))
	if s == nil {
		t.Fatalf("unreadable: %s", line)
	}
	return s
}

// The light is the core's health as is; no status, or one past its
// validUntil, is red. Busy pulses, only while the status holds.
func TestTheLight(t *testing.T) {
	for _, c := range []struct {
		name    string
		line    string
		now     time.Time
		light   Light
		pulsing bool
	}{
		{"ok", lineOK, fresh, Green, false},
		{"busy", lineBusy, fresh, Green, true},
		{"error, busy", lineError, fresh, Red, true},
		{"none", lineNone, fresh, Grey, false},
		{"attention", lineAttention, fresh, Yellow, false},
		{"attention, stale", lineAttention, stale, Red, false},
		{"ok, stale", lineOK, stale, Red, false},
		{"busy, stale", lineBusy, stale, Red, false},
		{"none, stale", lineNone, stale, Red, false},
		{"no heartbeat", lineNoHeartbeat, fresh, Red, false},
		{"no status", "", fresh, Red, false},
	} {
		var s *cli.RunStatus
		if c.line != "" {
			s = status(t, c.line)
		}
		if got := LightFor(s, c.now); got != c.light {
			t.Errorf("%s: light %s, want %s", c.name, got, c.light)
		}
		if got := Pulsing(s, c.now); got != c.pulsing {
			t.Errorf("%s: pulsing %v, want %v", c.name, got, c.pulsing)
		}
		// The pulse dims the dot only while pulsing.
		if got := FrameFor(s, c.now, true); got != (Frame{Light: c.light, Dim: c.pulsing}) {
			t.Errorf("%s: frame %+v", c.name, got)
		}
		if got := FrameFor(s, c.now, false); got.Dim {
			t.Errorf("%s: dimmed off the pulse", c.name)
		}
	}
}

func TestFramesNameTheirIcons(t *testing.T) {
	var files []string
	for _, f := range Frames() {
		files = append(files, f.File())
	}
	want := []string{"status-green.png", "status-green-dim.png", "status-yellow.png", "status-yellow-dim.png",
		"status-red.png", "status-red-dim.png", "status-grey.png", "status-grey-dim.png"}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("%v", files)
	}
}

var updatesItem = MenuItem{Text: "Manage Updates…", Action: Action{Kind: ShowWindow, Window: Window{Kind: UpdatesWindow}}}

func window(k WindowKind, routine string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: k, Routine: routine}}
}

// review is a routine's or hook's window, on its Turn On review when it
// needs one.
func review(k WindowKind, name string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: k, Routine: name, Review: true}}
}

// The rest of the menu after the status: Manage Updates… between
// separators, Routines ›, Notifications, Settings, Quit.
func tail(routines ...MenuItem) []MenuItem {
	sub := append([]MenuItem{{Text: "All Routines…", Action: window(RoutinesWindow, "")}, {Separator: true}}, routines...)
	return []MenuItem{
		{Separator: true},
		updatesItem,
		{Separator: true},
		{Text: "Routines", Submenu: sub},
		{Text: "Notifications", Action: window(NotificationsWindow, "")},
		{Text: "Settings", Action: window(SettingsWindow, "")},
		{Separator: true},
		{Text: "Quit", Action: Action{Kind: Quit}},
	}
}

func TestTheMenu(t *testing.T) {
	version := MenuItem{Text: "Acme Autonomator 2.1.0" + strings.Repeat("\u2007", 12)}
	theirs := Remote{
		Routines: []cli.RoutineInfo{
			{Name: "homelab:backup", Remote: "homelab", Health: "ok", Summary: "Next: 02:00"},
			{Name: "nas:sync", Remote: "nas", RemoteState: "unreachable", Health: "none"},
		},
		Hooks: []cli.HookInfo{{Name: "homelab:tell", Remote: "homelab", Health: "error", Summary: "tell can't run"}},
	}
	for _, c := range []struct {
		name   string
		line   string
		now    time.Time
		want   []MenuItem
		remote Remote
	}{
		{"ok: the summary, and each routine with its health and summary", lineOK, fresh, append([]MenuItem{
			version, {Text: "All good"},
		}, tail(
			MenuItem{Text: "weekly_report — Next: tomorrow 09:20", Health: "ok", Action: review(RoutineWindow, "weekly_report")},
			MenuItem{Text: "standup — Paused", Health: "none", Action: review(RoutineWindow, "standup")},
		)...), Remote{}},
		{"error: each reason (a failed run's with a red dot, opening its routine on it; setup's, Setup), and no Finish Setup… of its own", lineError, fresh, append([]MenuItem{
			version,
			{Text: "standup needs a sign-in", Health: "error", Action: onRun(RoutineWindow, "standup", "r-42")},
			{Text: "Finish Setup (1 to do)…", Action: window(SetupWindow, "")},
		}, tail(
			MenuItem{Text: "standup — standup failed", Health: "error", Action: review(RoutineWindow, "standup")},
		)...), Remote{}},
		{"stale: not responding, the last routines stand", lineError, stale, append([]MenuItem{
			version, {Text: "Not responding"},
		}, tail(
			MenuItem{Text: "standup — standup failed", Health: "error", Action: review(RoutineWindow, "standup")},
		)...), Remote{}},
		{"hooks: their own submenu after Routines ›; a reason about one opens its window, or its window on its run; one about a watcher, the watcher's window; Notifications (2)", lineHooks, fresh, append([]MenuItem{
			version,
			{Text: "open-meet can't run", Action: review(HookWindow, "open-meet")},
			{Text: "brief failed", Health: "error", Action: onRun(HookWindow, "brief", "brief/r1")},
			{Text: "cal is failing: no network (open-meet and brief listen to it)", Action: window(WatcherWindow, "cal")},
			{Text: "standup can't be scheduled", Action: review(RoutineWindow, "standup")},
			{Text: "Needs acknowledgement", Health: "attention", Action: window(NotificationsWindow, "")},
		}, withHooks(waiting(2, tail(
			MenuItem{Text: "standup — Next: tomorrow 09:20", Health: "ok", Action: review(RoutineWindow, "standup")},
		)),
			MenuItem{Text: "brief — Paused", Health: "none", Action: review(HookWindow, "brief")},
			MenuItem{Text: "open-meet — open-meet can't run", Health: "error", Action: review(HookWindow, "open-meet")},
		)...), Remote{}},
		{"remotes: their reasons as the core words them, opening what they're about there; one about the remote itself, Settings", lineRemotes, fresh, append([]MenuItem{
			version,
			{Text: "standup failed", Health: "error", Action: onRun(RoutineWindow, "standup", "r1")},
			{Text: "homelab: backup failed", Health: "error", Action: onRun(RoutineWindow, "homelab:backup", "homelab:r2")},
			{Text: "homelab: tell can't run", Action: review(HookWindow, "homelab:tell")},
			{Text: "nas can't be reached (since 2 minutes ago)", Action: window(SettingsWindow, "")},
		}, tail(MenuItem{Text: "No routines"})...), Remote{}},
		{"gaps: a yellow reason, opening its routine's or hook's window on resolving them", lineGaps, fresh, append([]MenuItem{
			version,
			{Text: "timesheet: 3 runs to catch up, the oldest Mon 1 Dec 09:00", Health: "attention", Action: onGaps(RoutineWindow, "timesheet")},
			{Text: "homelab: tell: 1 run to catch up", Health: "attention", Action: onGaps(HookWindow, "homelab:tell")},
		}, tail(
			MenuItem{Text: "timesheet — 3 runs to catch up", Health: "attention", Action: review(RoutineWindow, "timesheet")},
		)...), Remote{}},
		{"remote rows: after mine, below a separator, named with their remote, opening theirs", lineHooks, fresh, append([]MenuItem{
			version,
			{Text: "open-meet can't run", Action: review(HookWindow, "open-meet")},
			{Text: "brief failed", Health: "error", Action: onRun(HookWindow, "brief", "brief/r1")},
			{Text: "cal is failing: no network (open-meet and brief listen to it)", Action: window(WatcherWindow, "cal")},
			{Text: "standup can't be scheduled", Action: review(RoutineWindow, "standup")},
			{Text: "Needs acknowledgement", Health: "attention", Action: window(NotificationsWindow, "")},
		}, withHooks(waiting(2, tail(
			MenuItem{Text: "standup — Next: tomorrow 09:20", Health: "ok", Action: review(RoutineWindow, "standup")},
			separator(),
			MenuItem{Text: "homelab:backup — Next: 02:00", Health: "ok", Action: review(RoutineWindow, "homelab:backup")},
			MenuItem{Text: "nas:sync", Health: "none", Action: review(RoutineWindow, "nas:sync")},
		)),
			MenuItem{Text: "brief — Paused", Health: "none", Action: review(HookWindow, "brief")},
			MenuItem{Text: "open-meet — open-meet can't run", Health: "error", Action: review(HookWindow, "open-meet")},
			separator(),
			MenuItem{Text: "homelab:tell — tell can't run", Health: "error", Action: review(HookWindow, "homelab:tell")},
		)...), theirs},
		{"only remote rows: no separator, and no hooks of mine", lineRemotes, fresh, append([]MenuItem{
			version,
			{Text: "standup failed", Health: "error", Action: onRun(RoutineWindow, "standup", "r1")},
			{Text: "homelab: backup failed", Health: "error", Action: onRun(RoutineWindow, "homelab:backup", "homelab:r2")},
			{Text: "homelab: tell can't run", Action: review(HookWindow, "homelab:tell")},
			{Text: "nas can't be reached (since 2 minutes ago)", Action: window(SettingsWindow, "")},
		}, withHooks(tail(
			MenuItem{Text: "homelab:backup — Next: 02:00", Health: "ok", Action: review(RoutineWindow, "homelab:backup")},
			MenuItem{Text: "nas:sync", Health: "none", Action: review(RoutineWindow, "nas:sync")},
		),
			MenuItem{Text: "homelab:tell — tell can't run", Health: "error", Action: review(HookWindow, "homelab:tell")},
		)...), theirs},
		{"no routines", lineNone, fresh, append([]MenuItem{version, {Text: "No routines enabled"}}, tail(MenuItem{Text: "No routines"})...), Remote{}},
		{"no status", "", fresh, append([]MenuItem{version, {Text: "Not responding"}}, tail(MenuItem{Text: "Not responding"})...), Remote{}},
	} {
		var s *cli.RunStatus
		if c.line != "" {
			s = status(t, c.line)
		}
		got := Menu("Acme Autonomator", "2.1.0", s, c.now, updatesItem, c.remote)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// onRun is a routine's or hook's window on one of its runs.
func onRun(k WindowKind, name, run string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: k, Routine: name, Run: run}}
}

func onGaps(k WindowKind, name string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: k, Routine: name, Gaps: true}}
}

// waiting is a menu's tail with Notifications saying how many wait.
func waiting(n int, tail []MenuItem) []MenuItem {
	for i := range tail {
		if tail[i].Text == "Notifications" {
			tail[i].Text = "Notifications (" + string(rune('0'+n)) + ")"
		}
	}
	return tail
}

// withHooks puts Hooks › after Routines › in a menu's tail.
func withHooks(tail []MenuItem, hooks ...MenuItem) []MenuItem {
	sub := append([]MenuItem{{Text: "All Hooks…", Action: window(HooksWindow, "")}, {Separator: true}}, hooks...)
	out := append([]MenuItem{}, tail[:4]...)
	out = append(out, MenuItem{Text: "Hooks", Submenu: sub})
	return append(out, tail[4:]...)
}

// The version line is padded to the menu's width, never cut.
func TestTheVersionLineWidensTheMenu(t *testing.T) {
	if got := widened("A 1"); utf8.RuneCountInString(got) != MenuWidth || !strings.HasPrefix(got, "A 1\u2007") {
		t.Fatalf("%q", got)
	}
	long := strings.Repeat("x", MenuWidth+1)
	if widened(long) != long {
		t.Fatal("a long line was changed")
	}
}

// A long text ends in an ellipsis rather than widening the menu.
func TestLongTextIsShortened(t *testing.T) {
	long := ""
	for range 30 {
		long += "word "
	}
	s := status(t, lineNone)
	s.Summary = long
	got := Menu("A", "1", s, fresh, updatesItem, Remote{})[1].Text
	if r := []rune(got); len(r) != MenuText || r[len(r)-1] != '…' {
		t.Fatalf("%q", got)
	}
}

func TestReopenWindowFollowsSetupLeft(t *testing.T) {
	if w := ReopenWindow(&cli.RunStatus{SetupLeft: []string{"sign-in"}}); w.Kind != SetupWindow {
		t.Fatal(w)
	}
	if w := ReopenWindow(&cli.RunStatus{}); w.Kind != SettingsWindow {
		t.Fatal(w)
	}
	if w := ReopenWindow(nil); w.Kind != SettingsWindow {
		t.Fatal(w)
	}
}

// A menu whose rows only say something else, or show another colour or
// action, is changed in place; one with a row more, a dot gained or a row
// turned enabled is rebuilt.
func TestSameShape(t *testing.T) {
	base := []MenuItem{{Text: "v1"}, separator(), {Text: "Routines", Submenu: []MenuItem{
		{Text: "a — Paused", Health: "none", Action: Action{Kind: ShowWindow}},
	}}}
	relabelled := []MenuItem{{Text: "v2"}, separator(), {Text: "Routines", Submenu: []MenuItem{
		{Text: "a — Next: 20:00", Health: "ok", Action: onRun(RoutineWindow, "a", "r1")},
	}}}
	if !SameShape(base, relabelled) {
		t.Error("new labels, colours and actions rebuild the menu")
	}
	for name, other := range map[string][]MenuItem{
		"a routine more": {{Text: "v1"}, separator(), {Text: "Routines", Submenu: []MenuItem{
			{Text: "a", Health: "none", Action: Action{Kind: ShowWindow}}, {Text: "b", Health: "ok", Action: Action{Kind: ShowWindow}},
		}}},
		"a dot lost": {{Text: "v1"}, separator(), {Text: "Routines", Submenu: []MenuItem{
			{Text: "a", Action: Action{Kind: ShowWindow}},
		}}},
		"a row enabled": {{Text: "v1", Action: Action{Kind: ShowWindow}}, separator(), {Text: "Routines", Submenu: []MenuItem{
			{Text: "a", Health: "none", Action: Action{Kind: ShowWindow}},
		}}},
		"a separator moved": {separator(), {Text: "v1"}, {Text: "Routines", Submenu: []MenuItem{
			{Text: "a", Health: "none", Action: Action{Kind: ShowWindow}},
		}}},
	} {
		if SameShape(base, other) {
			t.Errorf("%s: changed in place", name)
		}
	}
}
