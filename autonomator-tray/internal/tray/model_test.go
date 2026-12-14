package tray

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	lineOK = `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"ok","busy":false,` +
		`"summary":"All good","routines":[{"name":"weekly_report","enabled":true,"health":"ok","summary":"Next: tomorrow 09:20"},` +
		`{"name":"standup","enabled":false,"health":"none","summary":"Paused"}]}`
	lineBusy = `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"ok","busy":true,` +
		`"summary":"Running standup","routines":[]}`
	lineError = `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"error","busy":true,` +
		`"setupLeft":["Choose the model backend"],"routines":[{"name":"standup","enabled":true,"health":"error","summary":"standup failed"}],` +
		`"reasons":[{"action":"show-run","routine":"standup","text":"standup needs a sign-in","detail":"tracker: token expired","run":"r-42","failed":true,"health":"error"},` +
		`{"action":"show-setup","text":"Finish Setup (1 to do)…","health":"error"}]}`
	lineNone = `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"none","busy":false,` +
		`"summary":"No automations enabled","routines":[]}`
	lineHooks = `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"error","busy":false,` +
		`"routines":[{"name":"standup","enabled":true,"health":"ok","summary":"Next: tomorrow 09:20"},` +
		`{"name":"brief","section":"hooks","stream":"cal","enabled":false,"health":"none","summary":"Paused"},` +
		`{"name":"open-meet","section":"hooks","stream":"cal","enabled":true,"health":"error","summary":"open-meet can't run"}],` +
		`"reasons":[{"action":"show-run","routine":"open-meet","section":"hooks","review":true,"text":"open-meet can't run","detail":"it isn't trusted","health":"error"},` +
		`{"action":"show-run","routine":"brief","section":"hooks","text":"brief failed","run":"brief/r1","failed":true,"health":"error"},` +
		`{"action":"show-stream","stream":"cal","text":"cal is failing: no network (open-meet and brief listen to it)","health":"error"},` +
		`{"action":"show-setup","text":"Turn on standup…","health":"attention"},` +
		`{"action":"show-notifications","text":"Needs acknowledgement","detail":"a\nb","health":"attention"}],` +
		`"pendingAcknowledgements":73,"waiting":[{"id":"n1","title":"a"},{"id":"n2","title":"b"}]}`
	lineAttention = `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"attention","busy":false,` +
		`"routines":[],"reasons":[{"action":"show-notifications","text":"Needs acknowledgement","detail":"a","health":"attention"}],"pendingAcknowledgements":1,"waiting":[{"id":"n1","title":"a"}]}`
	lineGaps = `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"attention","busy":false,` +
		`"routines":[{"name":"timesheet","enabled":true,"health":"attention","summary":"3 runs to catch up","gaps":3}],` +
		`"reasons":[{"action":"show-run","routine":"timesheet","text":"timesheet: 3 runs to catch up, the oldest Mon 1 Dec 09:00","gaps":true,"health":"attention"},` +
		`{"action":"show-run","routine":"homelab:tell","remote":"homelab","text":"homelab: tell: 1 run to catch up","gaps":true,"health":"attention"}]}`
	lineRemotes = `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z","health":"error","busy":false,` +
		`"routines":[],"reasons":[{"action":"show-run","routine":"standup","text":"standup failed","run":"r1","failed":true,"health":"error"},` +
		`{"action":"show-run","remote":"homelab","routine":"homelab:backup","text":"homelab: backup failed","run":"homelab:r2","failed":true,"health":"error"},` +
		`{"action":"show-run","remote":"homelab","routine":"homelab:tell","section":"hooks","review":true,"text":"homelab: tell can't run","health":"error"},` +
		`{"action":"show-remotes","remote":"nas","text":"nas can't be reached (since 2 minutes ago)","health":"error"}],` +
		`"remotes":[{"name":"homelab","state":"connected","since":"2026-11-17T08:00:00Z","schedulerAlive":true,"health":"error","rowsRevision":3,"notificationsRevision":1},` +
		`{"name":"nas","state":"unreachable","since":"2026-11-17T08:03:00Z","schedulerAlive":false,"health":"error","rowsRevision":0,"notificationsRevision":0}]}`
	lineNoHeartbeat = `{"schemaVersion":3,"updatedAt":"2026-11-17T08:05:00Z","health":"ok","busy":true,"routines":[]}`
)

var (
	fresh = time.Date(2026, 11, 17, 8, 5, 30, 0, time.UTC)
	stale = time.Date(2026, 11, 17, 8, 6, 1, 0, time.UTC)
)

func status(t *testing.T, line string) *contract.RunStatus {
	t.Helper()
	s := cli.ParseStatus([]byte(line))
	if s == nil {
		t.Fatalf("unreadable: %s", line)
	}
	for i := range s.Entries {
		s.Entries[i].Target = rowTarget(s.Entries[i].Name)
	}
	return s
}

func rowTarget(name string) contract.RunStatusTarget {
	return contract.RunStatusTarget{Action: "show-run", Hook: name, Review: true, Command: []string{"automations", "trust", name, "--resume"}}
}

func row(name string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: AutomationWindow, Name: name, Review: true,
		Terminal: []string{"automations", "trust", name, "--resume"}}}
}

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
		{"none", lineNone, fresh, Grey, false},
		{"attention", lineAttention, fresh, Yellow, false},
		{"attention, stale", lineAttention, stale, Red, false},
		{"ok, stale", lineOK, stale, Red, false},
		{"no heartbeat", lineNoHeartbeat, fresh, Red, false},
		{"no status", "", fresh, Red, false},
	} {
		var s *contract.RunStatus
		if c.line != "" {
			s = status(t, c.line)
		}
		if got := LightFor(s, c.now); got != c.light {
			t.Errorf("%s: light %s, want %s", c.name, got, c.light)
		}
		if got := Pulsing(s, c.now); got != c.pulsing {
			t.Errorf("%s: pulsing %v, want %v", c.name, got, c.pulsing)
		}
		if got := FrameFor(s, c.now, true); got != (Frame{Light: c.light, Dim: c.pulsing}) {
			t.Errorf("%s: frame %+v", c.name, got)
		}
		if got := FrameFor(s, c.now, false); got.Dim {
			t.Errorf("%s: dimmed off the pulse", c.name)
		}
	}
}

var updatesItem = MenuItem{Text: "Manage Updates…", Action: Action{Kind: ShowWindow, Window: Window{Kind: UpdatesWindow}}}

func window(k WindowKind, routine string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: k, Name: routine}}
}

func review(k WindowKind, name string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: k, Name: name, Review: true}}
}

func tail(rows ...MenuItem) []MenuItem {
	sub := append([]MenuItem{{Text: "All Automations…", Action: window(AutomationsWindow, "")}, {Separator: true}}, rows...)
	return []MenuItem{
		{Separator: true},
		updatesItem,
		{Separator: true},
		{Text: "Automations", Submenu: sub},
		{Text: "Notifications", Action: window(NotificationsWindow, "")},
		{Text: "Settings", Action: window(SettingsWindow, "")},
		{Separator: true},
		{Text: "Quit", Action: Action{Kind: Quit}},
	}
}

func TestTheMenu(t *testing.T) {
	version := MenuItem{Text: "Acme Autonomator 2.1.0" + strings.Repeat("\u2007", 12)}
	theirs := []contract.HookView{
		{RunStatusEntry: contract.RunStatusEntry{Name: "homelab:backup", Health: "ok", Summary: "Next: 02:00", Target: rowTarget("homelab:backup")}, Remote: "homelab"},
		{RunStatusEntry: contract.RunStatusEntry{Name: "nas:sync", Health: "none", Target: rowTarget("nas:sync")}, Remote: "nas", RemoteState: "unreachable"},
		{RunStatusEntry: contract.RunStatusEntry{Name: "homelab:tell", Health: "error", Summary: "tell can't run", Target: rowTarget("homelab:tell")}, Remote: "homelab"},
	}
	for _, c := range []struct {
		name   string
		line   string
		now    time.Time
		want   []MenuItem
		remote []contract.HookView
	}{
		{"ok: the summary, and each routine with its health and summary", lineOK, fresh, append([]MenuItem{
			version, {Text: "All good"},
		}, tail(
			MenuItem{Text: "weekly_report — Next: tomorrow 09:20", Health: "ok", Action: row("weekly_report")},
			MenuItem{Text: "standup — Paused", Health: "none", Action: row("standup")},
		)...), nil},
		{"reasons: each opens what its action says, dotted by its health; Notifications counts every pending acknowledgement", lineHooks, fresh, append([]MenuItem{
			version,
			{Text: "open-meet can't run", Health: "error", Action: review(AutomationWindow, "open-meet")},
			{Text: "brief failed", Health: "error", Action: onRun(AutomationWindow, "brief", "brief/r1")},
			{Text: "cal is failing: no network (open-meet and brief listen to it)", Health: "error", Action: window(StreamWindow, "cal")},
			{Text: "Turn on standup…", Health: "attention", Action: window(SetupWindow, "")},
			{Text: "Needs acknowledgement", Health: "attention", Action: window(NotificationsWindow, "")},
		}, waiting(73, tail(
			MenuItem{Text: "standup — Next: tomorrow 09:20", Health: "ok", Action: row("standup")},
			MenuItem{Text: "brief — Paused", Health: "none", Action: row("brief")},
			MenuItem{Text: "open-meet — open-meet can't run", Health: "error", Action: row("open-meet")},
		))...), nil},
		{"remotes: their reasons as the core words them, opening what they're about there; one about the remote itself, Settings", lineRemotes, fresh, append([]MenuItem{
			version,
			{Text: "standup failed", Health: "error", Action: onRun(AutomationWindow, "standup", "r1")},
			{Text: "homelab: backup failed", Health: "error", Action: onRun(AutomationWindow, "homelab:backup", "homelab:r2")},
			{Text: "homelab: tell can't run", Health: "error", Action: review(AutomationWindow, "homelab:tell")},
			{Text: "nas can't be reached (since 2 minutes ago)", Health: "error", Action: window(SettingsWindow, "")},
		}, tail(MenuItem{Text: "No automations"})...), nil},
		{"gaps: a yellow reason, opening its window on resolving them", lineGaps, fresh, append([]MenuItem{
			version,
			{Text: "timesheet: 3 runs to catch up, the oldest Mon 1 Dec 09:00", Health: "attention", Action: onGaps(AutomationWindow, "timesheet")},
			{Text: "homelab: tell: 1 run to catch up", Health: "attention", Action: onGaps(AutomationWindow, "homelab:tell")},
		}, tail(
			MenuItem{Text: "timesheet — 3 runs to catch up", Health: "attention", Action: row("timesheet")},
		)...), nil},
		{"remote rows: after mine, below a separator, named with their remote, opening theirs", lineHooks, fresh, append([]MenuItem{
			version,
			{Text: "open-meet can't run", Health: "error", Action: review(AutomationWindow, "open-meet")},
			{Text: "brief failed", Health: "error", Action: onRun(AutomationWindow, "brief", "brief/r1")},
			{Text: "cal is failing: no network (open-meet and brief listen to it)", Health: "error", Action: window(StreamWindow, "cal")},
			{Text: "Turn on standup…", Health: "attention", Action: window(SetupWindow, "")},
			{Text: "Needs acknowledgement", Health: "attention", Action: window(NotificationsWindow, "")},
		}, waiting(73, tail(
			MenuItem{Text: "standup — Next: tomorrow 09:20", Health: "ok", Action: row("standup")},
			MenuItem{Text: "brief — Paused", Health: "none", Action: row("brief")},
			MenuItem{Text: "open-meet — open-meet can't run", Health: "error", Action: row("open-meet")},
			separator(),
			MenuItem{Text: "homelab:backup — Next: 02:00", Health: "ok", Action: row("homelab:backup")},
			MenuItem{Text: "nas:sync", Health: "none", Action: row("nas:sync")},
			MenuItem{Text: "homelab:tell — tell can't run", Health: "error", Action: row("homelab:tell")},
		))...), theirs},
		{"no status", "", fresh, append([]MenuItem{version, {Text: "Not responding"}}, tail(MenuItem{Text: "Not responding"})...), nil},
	} {
		var s *contract.RunStatus
		if c.line != "" {
			s = status(t, c.line)
		}
		got := Menu("Acme Autonomator", "2.1.0", s, c.now, false, updatesItem, c.remote)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestTheMenuShowsTenRowsRunningAndProblemsFirstAndTheirCountBeyond(t *testing.T) {
	s := status(t, lineOK)
	s.Entries = nil
	for i := 1; i <= 12; i++ {
		s.Entries = append(s.Entries, contract.RunStatusEntry{Name: fmt.Sprintf("r%02d", i), Health: "ok"})
	}
	s.Entries[10].Health, s.Entries[11].Running = "error", true
	var got []string
	for _, it := range Menu("Acme", "1.0", s, fresh, true, updatesItem, nil)[5].Submenu[2:] {
		got = append(got, fmt.Sprintf("%s %s %v", it.Text, it.Health, it.Dim))
	}
	want := []string{}
	for i := 1; i <= 8; i++ {
		want = append(want, fmt.Sprintf("r%02d ok false", i))
	}
	want = append(want, "r11 error false", "r12 ok true", "  false", "And 2 more…  false")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func onRun(k WindowKind, name, run string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: k, Name: name, Run: run}}
}

func onGaps(k WindowKind, name string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: k, Name: name, Gaps: true}}
}

func waiting(n int, tail []MenuItem) []MenuItem {
	for i := range tail {
		if tail[i].Text == "Notifications" {
			tail[i].Text = "Notifications (" + strconv.Itoa(n) + ")"
		}
	}
	return tail
}

func TestATargetOpensWhatItsActionSays(t *testing.T) {
	trust := []string{"automations", "trust", "open-meet", "--resume"}
	for _, c := range []struct {
		target contract.RunStatusTarget
		want   Action
	}{
		{contract.RunStatusTarget{Action: "show-run", Hook: "standup", Run: "standup/r1"}, onRun(AutomationWindow, "standup", "standup/r1")},
		{contract.RunStatusTarget{Action: "show-run", Hook: "open-meet", Run: "r2"}, onRun(AutomationWindow, "open-meet", "r2")},
		{contract.RunStatusTarget{Action: "show-run", Hook: "open-meet", Review: true, Command: trust},
			Action{Kind: ShowWindow, Window: Window{Kind: AutomationWindow, Name: "open-meet", Review: true, Terminal: trust}}},
		{contract.RunStatusTarget{Action: "show-run", Hook: "open-meet"}, window(AutomationWindow, "open-meet")},
		{contract.RunStatusTarget{Action: "show-run", Hook: "timesheet", Gaps: true}, onGaps(AutomationWindow, "timesheet")},
		{contract.RunStatusTarget{Action: "show-run", Run: "standup/r1"}, Action{Kind: ShowRun, Run: "standup/r1"}},
		{contract.RunStatusTarget{Action: "show-stream", Stream: "keys"}, window(StreamWindow, "keys")},
		{contract.RunStatusTarget{Action: "show-setup"}, window(SetupWindow, "")},
		{contract.RunStatusTarget{Action: "show-updates"}, window(UpdatesWindow, "")},
		{contract.RunStatusTarget{Action: "show-notifications"}, window(NotificationsWindow, "")},
		{contract.RunStatusTarget{Action: "show-remotes", Remote: "nas"}, window(SettingsWindow, "")},
		{contract.RunStatusTarget{Action: "open-url", URL: "https://example.com/x"}, Action{Kind: OpenLink, URL: "https://example.com/x"}},
		{contract.RunStatusTarget{Action: "show-app"}, window(AutomationsWindow, "")},
	} {
		if got := Target(c.target); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v: %+v, want %+v", c.target, got, c.want)
		}
	}
}

func TestReopenWindowFollowsSetupLeft(t *testing.T) {
	if w := ReopenWindow(&contract.RunStatus{SetupLeft: []string{"sign-in"}}); w.Kind != SetupWindow {
		t.Fatal(w)
	}
	if w := ReopenWindow(&contract.RunStatus{}); w.Kind != SettingsWindow {
		t.Fatal(w)
	}
	if w := ReopenWindow(nil); w.Kind != SettingsWindow {
		t.Fatal(w)
	}
}

func TestSameShape(t *testing.T) {
	base := []MenuItem{{Text: "v1"}, separator(), {Text: "Routines", Submenu: []MenuItem{
		{Text: "a — Paused", Health: "none", Action: Action{Kind: ShowWindow}},
	}}}
	relabelled := []MenuItem{{Text: "v2"}, separator(), {Text: "Routines", Submenu: []MenuItem{
		{Text: "a — Next: 20:00", Health: "ok", Action: onRun(AutomationWindow, "a", "r1")},
	}}}
	more := []MenuItem{{Text: "v1"}, separator(), {Text: "Routines", Submenu: []MenuItem{
		{Text: "a", Health: "none", Action: Action{Kind: ShowWindow}}, {Text: "b", Health: "ok", Action: Action{Kind: ShowWindow}},
	}}}
	if !SameShape(base, relabelled) || SameShape(base, more) {
		t.Error("new labels rebuild the menu, or a routine more doesn't")
	}
}
