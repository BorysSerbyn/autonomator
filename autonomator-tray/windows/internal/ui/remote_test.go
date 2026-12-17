package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

const remoteRoutines = `[{"name":"standup","path":"p","servers":[],"tools":[],"enabled":true,"builtinTools":[],"trusted":true},
 {"name":"homelab:backup","path":"p","servers":[],"tools":[],"enabled":false,"builtinTools":[],"trusted":false,
  "remote":"homelab","remoteState":"unreachable"}]`

func remoteStatus() *contract.RunStatus {
	seen := time.Date(2026, 11, 21, 11, 0, 0, 0, time.UTC)
	until := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	return &contract.RunStatus{SchemaVersion: 3, ValidUntil: &until, Health: "error", Entries: []contract.RunStatusEntry{{Name: "homelab:backup", Remote: "homelab"}},
		Remotes: []contract.RunStatusRemote{{Name: "homelab", State: "unreachable", Health: "error", LastSeen: &seen, Text: "homelab can't be reached"}}}
}

func TestRemoteRoutinesHaveTheirOwnSection(t *testing.T) {
	f := newFakeCLI(t, map[string]string{"automations list --json": remoteRoutines, "paths --json": "@paths.json"})
	var opened []string
	r := NewHooks(f.CLI, window(t), now, func(n string) { opened = append(opened, n) }, func(string) {}, func(string) {})
	r.now = noon
	r.Update(remoteStatus())
	c := r.Content()
	mustShow(t, c, "standup", "homelab can't be reached", "homelab:backup")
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
		"remotes check --json":             `{"remotes":[],"agentProblem":"no SSH agent"}`,
	})
	s.remotes.confirm = func(_, _, _ string, yes func()) { yes() }
	c := s.Content()
	mustShow(t, c, "Remotes", "homelab", "me@homelab", "connected · Autonomator 6.0.0 · since Today at 11:00")
	s.remotes.name, s.remotes.destination, s.remotes.command = "nas", "me@nas", "/opt/autono"
	test.Tap(button(t, c, "Add"))
	mustShow(t, s.Content(), `restrict,command="/opt/autono serve" ssh-ed25519 KEY`)
	test.Tap(button(t, s.Content(), "Check"))
	mustShow(t, s.Content(), "no SSH agent", "No remotes.")
	s.remotes.list = []contract.RunStatusRemote{{Name: "homelab"}}
	s.refresh()
	test.Tap(button(t, s.Content(), "Remove…"))
	f.mustHaveRun(t, "remotes remove -- homelab")
}
