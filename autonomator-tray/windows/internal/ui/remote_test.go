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

func TestSettingsListsAddsChecksAndRemovesRemotes(t *testing.T) {
	s, f := newSettingsFor(t, map[string]string{
		"remotes list --json": `[{"name":"homelab","destination":"me@homelab","command":"autono","state":"connected","version":"6.0.0",
		 "since":"2026-11-21T11:00:00Z","stateText":"connected · Autonomator 6.0.0 · since Today at 11:00"}]`,
		"remotes add --command /opt/autono --json -- nas me@nas": `{"name":"nas","destination":"me@nas","command":"/opt/autono","state":"connected",
		 "authorizedKeys":"restrict,command=\"/opt/autono serve\" ssh-ed25519 KEY"}`,
		"settings list --scope app --json": "[]",
		"remotes check --json":             `{"remotes":[]}`,
	})
	s.remotes.confirm = func(_, _, _ string, yes func()) { yes() }
	c := s.Content()
	mustShow(t, c, "Remotes", "homelab", "me@homelab", "connected · Autonomator 6.0.0 · since Today at 11:00")
	s.Update(&contract.RunStatus{Nodes: remoteStatus().Nodes[:1]})
	form := all[*widget.Entry](c)[0]
	f.answer(t, "remotes list --json", `[{"name":"homelab","destination":"me@homelab","state":"unreachable","stateText":"unreachable · since Today at 12:03",
		"problems":[{"text":"can't reach homelab (since 12:03): timed out","fix":"run ssh me@homelab yourself","health":"error","action":"show-remotes"}]}]`)
	s.Update(remoteStatus())
	c = s.Content()
	mustShow(t, c, "unreachable · since Today at 12:03", "can't reach homelab (since 12:03): timed out", "run ssh me@homelab yourself")
	mustNotShow(t, c, "connected · Autonomator 6.0.0 · since Today at 11:00")
	if all[*widget.Entry](c)[0] != form {
		t.Error("a remote's change interrupts what's typed below it")
	}
	s.remotes.name, s.remotes.destination, s.remotes.command = "nas", "me@nas", "/opt/autono"
	test.Tap(button(t, c, "Add"))
	mustShow(t, s.Content(), `restrict,command="/opt/autono serve" ssh-ed25519 KEY`)
	test.Tap(button(t, s.Content(), "Check"))
	mustShow(t, s.Content(), "No remotes.")
	s.remotes.show([]contract.RunStatusRemote{{Name: "homelab"}}, "")
	test.Tap(button(t, s.Content(), "Remove…"))
	f.mustHaveRun(t, "remotes remove -- homelab")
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
