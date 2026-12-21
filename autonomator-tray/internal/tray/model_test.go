package tray

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const (
	head      = `"key":"core","name":"Acme Autonomator","target":{"action":"show-app"}`
	heartbeat = `"schemaVersion":5,"updatedAt":"2026-11-17T08:05:00Z","validUntil":"2026-11-17T08:06:00Z"`
	lineOK    = `{` + heartbeat + `,"nodes":[{` + head + `,"status":{"health":"ok","idling":true},"summary":"All good"}]}`
	lineBusy  = `{` + heartbeat + `,"nodes":[{` + head + `,"status":{"health":"ok","idling":false},"summary":"All good"}]}`
	lineNone  = `{` + heartbeat + `,"nodes":[{` + head + `,"status":{"health":"none","idling":true},"summary":"No automations enabled"}]}`
	lineHooks = `{` + heartbeat + `,"nodes":[{` + head + `,"status":{"health":"error","idling":true},"summary":"open-meet can't run",` +
		`"problemsBelow":[{"action":"show-run","routine":"open-meet","section":"hooks","review":true,"text":"open-meet can't run","fix":"it isn't trusted","health":"error","node":"automation:open-meet"},` +
		`{"action":"show-run","routine":"brief","section":"hooks","text":"brief failed","run":"brief/r1","health":"error","node":"automation:brief"},` +
		`{"action":"show-stream","stream":"cal","text":"cal is failing: no network","health":"error","node":"stream:cal"},` +
		`{"action":"show-setup","text":"Turn on standup…","health":"attention","setup":true,"node":"automation:standup"},` +
		`{"action":"show-notifications","text":"Needs acknowledgement","fix":"a\nb","health":"attention","node":"automation:brief"}]}]}`
	lineAttention = `{` + heartbeat + `,"nodes":[{` + head + `,"status":{"health":"attention","idling":true},"summary":"Needs acknowledgement",` +
		`"problemsBelow":[{"action":"show-notifications","text":"Needs acknowledgement","fix":"a","health":"attention","node":"automation:brief"}]}]}`
	lineGaps = `{` + heartbeat + `,"nodes":[{` + head + `,"status":{"health":"attention","idling":true},"summary":"timesheet: 3 runs to catch up, the oldest Mon 1 Dec 09:00",` +
		`"problemsBelow":[{"action":"show-run","routine":"timesheet","text":"timesheet: 3 runs to catch up, the oldest Mon 1 Dec 09:00","gaps":true,"health":"attention","node":"automation:timesheet"},` +
		`{"action":"show-run","routine":"homelab:tell","remote":"homelab","text":"homelab: tell: 1 run to catch up","gaps":true,"health":"attention","node":"automation:homelab:tell"}]}]}`
	lineRemotes = `{` + heartbeat + `,"nodes":[{` + head + `,"status":{"health":"error","idling":true},"summary":"core can't save its history",` +
		`"problems":[{"action":"show-app","text":"core can't save its history","health":"error","node":"core"}],` +
		`"problemsBelow":[{"action":"show-run","routine":"standup","text":"standup failed","run":"r1","health":"error","node":"automation:standup"},` +
		`{"action":"show-run","remote":"homelab","routine":"homelab:backup","text":"homelab: backup failed","run":"homelab:r2","health":"error","node":"automation:homelab:backup"},` +
		`{"action":"show-remotes","remote":"nas","text":"nas can't be reached (since 2 minutes ago)","health":"error","node":"remote:nas"}]}]}`
	lineNoHeartbeat = `{"schemaVersion":5,"updatedAt":"2026-11-17T08:05:00Z","nodes":[{` + head + `,"status":{"health":"ok","idling":false}}]}`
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
	return s
}

func listed(entries ...contract.RunStatusEntry) []contract.HookView {
	rows := []contract.HookView{}
	for _, e := range entries {
		e.Target = rowTarget(e.Name)
		rows = append(rows, contract.HookView{RunStatusEntry: e})
	}
	return rows
}

func rowTarget(name string) contract.RunStatusTarget {
	return contract.RunStatusTarget{Action: "show-run", Hook: name, Review: true}
}

func row(name string) Action {
	return Action{Kind: ShowWindow, Window: Window{Kind: AutomationWindow, Name: name, Review: true}}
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
	hooks := listed(
		contract.RunStatusEntry{Name: "standup", Health: "ok", Summary: "Next: tomorrow 09:20"},
		contract.RunStatusEntry{Name: "brief", Health: "none", Summary: "Paused"},
		contract.RunStatusEntry{Name: "open-meet", Health: "error", Summary: "open-meet can't run"},
		contract.RunStatusEntry{Name: "homelab:backup", Remote: "homelab", Health: "ok", Summary: "Next: 02:00"},
		contract.RunStatusEntry{Name: "nas:sync", Remote: "nas", Health: "none"},
	)
	for _, c := range []struct {
		name string
		line string
		rows []contract.HookView
		want []MenuItem
	}{
		{"ok: the head's summary, and each row with its health and summary", lineOK, listed(
			contract.RunStatusEntry{Name: "weekly_report", Health: "ok", Summary: "Next: tomorrow 09:20"},
			contract.RunStatusEntry{Name: "standup", Health: "none", Summary: "Paused"},
		), append([]MenuItem{version, {Text: "All good"}}, tail(
			MenuItem{Text: "weekly_report — Next: tomorrow 09:20", Health: "ok", Action: row("weekly_report")},
			MenuItem{Text: "standup — Paused", Health: "none", Action: row("standup")},
		)...)},
		{"problems reaching the head: each opens what its action says, dotted by its health; rows in the list's order, a remote's named with it", lineHooks, hooks, append([]MenuItem{
			version,
			{Text: "open-meet can't run", Health: "error", Action: review(AutomationWindow, "open-meet")},
			{Text: "brief failed", Health: "error", Action: onRun(AutomationWindow, "brief", "brief/r1")},
			{Text: "cal is failing: no network", Health: "error", Action: window(StreamWindow, "cal")},
			{Text: "Turn on standup…", Health: "attention", Action: window(SetupWindow, "")},
			{Text: "Needs acknowledgement", Health: "attention", Action: window(NotificationsWindow, "")},
		}, tail(
			MenuItem{Text: "standup — Next: tomorrow 09:20", Health: "ok", Action: row("standup")},
			MenuItem{Text: "brief — Paused", Health: "none", Action: row("brief")},
			MenuItem{Text: "open-meet — open-meet can't run", Health: "error", Action: row("open-meet")},
			MenuItem{Text: "homelab:backup — Next: 02:00", Health: "ok", Action: row("homelab:backup")},
			MenuItem{Text: "nas:sync", Health: "none", Action: row("nas:sync")},
		)...)},
		{"the head's own problems first, then those from below; a remote's open what they're about there, one about the remote itself Settings", lineRemotes, []contract.HookView{}, append([]MenuItem{
			version,
			{Text: "core can't save its history", Health: "error", Action: window(AutomationsWindow, "")},
			{Text: "standup failed", Health: "error", Action: onRun(AutomationWindow, "standup", "r1")},
			{Text: "homelab: backup failed", Health: "error", Action: onRun(AutomationWindow, "homelab:backup", "homelab:r2")},
			{Text: "nas can't be reached (since 2 minutes ago)", Health: "error", Action: window(SettingsWindow, "")},
		}, tail(MenuItem{Text: "No automations"})...)},
		{"gaps: a yellow problem, opening its window on resolving them", lineGaps, nil, append([]MenuItem{
			version,
			{Text: "timesheet: 3 runs to catch up, the oldest Mon 1 Dec 09:00", Health: "attention", Action: onGaps(AutomationWindow, "timesheet")},
			{Text: "homelab: tell: 1 run to catch up", Health: "attention", Action: onGaps(AutomationWindow, "homelab:tell")},
		}, tail(MenuItem{Text: "Not responding"})...)},
		{"no status", "", nil, append([]MenuItem{version, {Text: "Not responding"}}, tail(MenuItem{Text: "Not responding"})...)},
	} {
		var s *contract.RunStatus
		if c.line != "" {
			s = status(t, c.line)
		}
		got := Menu("Acme Autonomator", "2.1.0", s, c.rows, fresh, false, updatesItem)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestTheMenuShowsTheFirstTenRowsAndTheCountBeyond(t *testing.T) {
	var entries []contract.RunStatusEntry
	for i := 1; i <= 12; i++ {
		entries = append(entries, contract.RunStatusEntry{Name: fmt.Sprintf("r%02d", i), Health: "ok"})
	}
	var got []string
	for _, it := range Menu("Acme", "1.0", status(t, lineOK), listed(entries...), fresh, true, updatesItem)[5].Submenu[2:] {
		got = append(got, it.Text)
	}
	want := []string{}
	for i := 1; i <= 10; i++ {
		want = append(want, fmt.Sprintf("r%02d", i))
	}
	want = append(want, "", "And 2 more…")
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

func TestATargetOpensWhatItsActionSays(t *testing.T) {
	for _, c := range []struct {
		target contract.RunStatusTarget
		want   Action
	}{
		{contract.RunStatusTarget{Action: "show-run", Hook: "standup", Run: "standup/r1"}, onRun(AutomationWindow, "standup", "standup/r1")},
		{contract.RunStatusTarget{Action: "show-run", Hook: "open-meet", Run: "r2"}, onRun(AutomationWindow, "open-meet", "r2")},
		{contract.RunStatusTarget{Action: "show-run", Hook: "open-meet", Review: true},
			Action{Kind: ShowWindow, Window: Window{Kind: AutomationWindow, Name: "open-meet", Review: true}}},
		{contract.RunStatusTarget{Action: "show-run", Hook: "open-meet"}, window(AutomationWindow, "open-meet")},
		{contract.RunStatusTarget{Action: "show-run", Hook: "timesheet", Gaps: true}, onGaps(AutomationWindow, "timesheet")},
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
