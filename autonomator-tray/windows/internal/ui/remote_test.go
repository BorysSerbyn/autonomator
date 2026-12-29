package ui

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const remoteRoutines = `[{"name":"standup","path":"p","servers":[],"tools":[],"enabled":true,"builtinTools":[],"trusted":true},
 {"name":"homelab:backup","path":"p","servers":[],"tools":[],"enabled":false,"builtinTools":[],"trusted":false,
  "remote":"homelab","remoteState":"unreachable"}]`

func remoteStatus() *contract.RunStatus {
	until := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	return &contract.RunStatus{SchemaVersion: 5, ValidUntil: &until, Nodes: []contract.RunStatusNode{
		{Key: "core", Status: contract.RunStatusNodeStatus{Health: "error", Idling: true}, Summary: "can't reach homelab", Below: []string{"remote:homelab"}},
		{Key: "remote:homelab", Name: "homelab", Status: contract.RunStatusNodeStatus{Health: "error", Idling: true}, Summary: "can't reach homelab"}}}
}

func TestRemoteRoutinesHaveTheirOwnSection(t *testing.T) {
	f := newFakeCLI(t, nil)
	var opened []string
	r := NewHooks(f.CLI, window(t), now, shows("[]"), nil, func(n string) { opened = append(opened, n) }, func(string) {}, func(string) {})
	r.now = noon
	r.UpdateWords(appWords(t))
	var rows []contract.HookView
	if err := json.Unmarshal([]byte(remoteRoutines), &rows); err != nil {
		t.Fatal(err)
	}
	r.Update(remoteStatus())
	r.UpdateRows(rows)
	c := r.Content()
	mustShow(t, c, "standup", "can't reach homelab", "homelab:backup")
	if len(buttons(c, "Turn On…")) != 0 {
		t.Fatal("a remote routine offers Turn On…")
	}
	test.Tap(all[*linkRow](c)[1])
	if len(opened) != 1 || opened[0] != "homelab:backup" {
		t.Fatalf("opened %q", opened)
	}
}

func TestARemoteRoutineOffersWhatItsActionsSay(t *testing.T) {
	r, f, _ := newRoutineFor(t, "homelab:backup", map[string]string{"automations show --json -- homelab:backup": `{"name":"homelab:backup",
	 "path":"p","servers":[],"tools":[],"enabled":true,"builtinTools":[],"trusted":true,"source":"","remote":"homelab","remoteState":"connected",
	 "health":"error","summary":"backup failed","running":true,"actions":[{"name":"run","label":"Run Now","command":["run","homelab:backup","--detach"]},
	 {"name":"dry-run","label":"Dry Run","command":["run","homelab:backup","--detach","--dry-run"]},{"name":"stop","label":"Stop","command":["stop","homelab:backup"]},
	 {"name":"pause","label":"Pause","command":["routines","pause","homelab:backup"]},{"name":"logs","label":"Logs","command":["routines","logs","homelab:backup"]}],"lastRun":{"id":"homelab:r1","outcome":"running"}}`})
	c := r.Content()
	mustShow(t, c, "Done on homelab", "backup failed")
	for _, off := range []string{"Report a Bug…", "Settings"} {
		if !button(t, c, off).Disabled() {
			t.Errorf("%s is offered", off)
		}
	}
	for _, gone := range []string{"Delete…", "Memories"} {
		if len(buttons(c, gone)) != 0 {
			t.Errorf("%s is shown", gone)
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

const (
	homelabIsFine = `{"count":"1 remote","remotes":[{"name":"homelab","destination":"me@homelab","state":"connected",
		"stateText":"connected · 6.0.0 · since Today at 11:00"}]}`
	homelabIsDown = `{"count":"1 remote","health":"error","summary":"can't reach homelab (since 12:03): timed out","remotes":[
		{"name":"homelab","destination":"me@homelab","state":"unreachable","stateText":"unreachable · since Today at 12:03","problems":[
		{"text":"can't reach homelab (since 12:03): timed out","fix":"run ssh me@homelab yourself","health":"error","action":"show-remotes"}]}]}`
)

func TestTheRemotesAreALineUntilItsOpened(t *testing.T) {
	s, f := newSettingsFor(t, map[string]string{"remotes list --json": homelabIsFine, "settings list --scope app --json": "[]",
		"remotes check --json": `{"count":"None","remotes":[]}`})
	s.remotes.confirm = func(_, _, _ string, yes func()) { yes() }
	mustShow(t, s.Content(), "Remotes", "1 remote")
	f.answer(t, "remotes list --json", homelabIsDown)
	f.push("remotes list --json")
	mustShow(t, s.Content(), "1 remote", "can't reach homelab (since 12:03): timed out")
	mustNotShow(t, s.Content(), "me@homelab")
	if len(buttons(s.Content(), "Check")) != 0 {
		t.Error("Check is offered while the rows it's about are hidden")
	}
	test.Tap(rowOf(t, s.Content(), "Remotes"))
	mustShow(t, s.Content(), "me@homelab", "unreachable · since Today at 12:03", "run ssh me@homelab yourself")
	test.Tap(button(t, s.Content(), "Remove…"))
	f.mustHaveRun(t, "remotes remove -- homelab")
	test.Tap(button(t, s.Content(), "Check"))
	mustShow(t, s.Content(), "None", "No remotes.")
	f.answer(t, "remotes list --json", "!the daemon isn't running")
	f.push("remotes list --json")
	test.Tap(rowOf(t, s.Content(), "Remotes"))
	mustShow(t, s.Content(), "the daemon isn't running")
}

func TestAddingARemoteKeepsWhatWasTypedUntilItAnswers(t *testing.T) {
	const adds = "remotes add --command /opt/autono --json -- nas me@nas"
	s, f := newSettingsFor(t, map[string]string{"remotes list --json": homelabIsDown, "settings list --scope app --json": "[]",
		adds: "!nas: connection timed out"})
	test.Tap(button(t, s.Content(), "Add…"))
	form := shownDialog(s.win)
	if !button(t, form, "Add").Disabled() {
		t.Error("Add is offered with nothing typed")
	}
	typed := all[*widget.Entry](form)
	for i, is := range []string{" nas", "me@nas ", "/opt/autono"} {
		typed[i].SetText(is)
	}
	test.Tap(button(t, form, "Add"))
	mustShow(t, shownDialog(s.win), "nas: connection timed out")
	if typed = all[*widget.Entry](shownDialog(s.win)); typed[1].Text != "me@nas " || typed[1].Disabled() {
		t.Error("what was typed is gone, or can't be changed")
	}
	f.answer(t, adds, `{"name":"nas","destination":"me@nas","state":"connected","stateText":"connected · 6.0.0",
		"authorizedKeys":"restrict,command=\"/opt/autono serve\""}`)
	test.Tap(button(t, shownDialog(s.win), "Add"))
	mustShow(t, shownDialog(s.win), "nas is added", "connected · 6.0.0", `restrict,command="/opt/autono serve"`)
	test.Tap(button(t, shownDialog(s.win), "Done"))
	if shownDialog(s.win) != nil {
		t.Error("it stays open")
	}
	mustNotShow(t, s.Content(), "me@homelab")
}

func TestTheSectionsOfRemotesKeepTheStatussOrderAsRowsMove(t *testing.T) {
	st := &contract.RunStatus{Nodes: []contract.RunStatusNode{{Key: "core", Below: []string{"automation:brief", "remote:attic", "remote:homelab", "remote:nas"}}}}
	for _, rows := range [][]string{{"homelab", "", "attic"}, {"attic", "homelab", ""}} {
		var got []string
		for _, sec := range sections(rows, func(remote string) string { return remote }, st) {
			got = append(got, sec.remote)
		}
		if !slices.Equal(got, []string{"", "attic", "homelab"}) {
			t.Errorf("%q in sections %q", rows, got)
		}
	}
}
