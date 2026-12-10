//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func hookFiles(t *testing.T, file, source, exe, body string) string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		must(t, os.WriteFile(filepath.Join(dir, exe), []byte("#!/bin/sh\n"+body), 0o755))
	}
	path := filepath.Join(dir, file)
	must(t, os.WriteFile(path, []byte(source), 0o600))
	return path
}

func TestHookCommands(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	stream := hookFiles(t, streams.DescriptionFile, "description: My calendar\nexecutable: ./watch\nmode: poll\ninterval: 30s\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "description: Opens Meet\nexecutable: ./act\nwrites: true\n"+
		"on: {stream: cal, type: meeting.started}\nstaleness: 2m\n", "act", "echo \"args: $*\"\ncat\n")
	prompt := hookFiles(t, "brief.prompt", "---\ndescription: Briefs me\nautonomator.on: {stream: cal, type: meeting.started}\nautonomator.outcome: {done: I have my brief, nothingToDo: []}\n"+
		"autonomator.builtinTools: [Bash]\n---\nBrief me on {{event.data.title}}.\n", "", "")

	if w := cliJSON[map[string]any](t, cfg, "streams", "add", "cal", "--from", stream); w["enabled"] != true || w["watcher"] != "cal" {
		t.Fatalf("%+v", w)
	}
	if review := cliJSON[map[string]any](t, cfg, "streams", "trust", "cal", "--check"); review["trusted"] != false || review["watcher"] != "cal" {
		t.Fatalf("streams trust --check, for apps from before streams too: %v", review)
	}
	cliSays(t, cfg, "Trusted cal", "streams", "trust", "cal", "--yes")
	if added := cliJSON[HookChange](t, cfg, "hooks", "add", "open-meet", "--from", program); added.Kind != "program" || *added.Enabled {
		t.Fatalf("%+v", added)
	}
	cliSays(t, cfg, "off and not trusted", "hooks", "add", "brief", "--from", prompt)
	list := cliJSON[[]HookInfo](t, cfg, "hooks", "list")
	if len(list) != 2 || list[1].Kind != "program" || list[1].On.Type != "meeting.started" || list[1].Staleness != "2m" || list[1].Enabled || list[1].Trusted {
		t.Fatalf("hooks list: %+v", list)
	}

	sample := hookFiles(t, "sample.json", `{"id": "m1", "type": "meeting.started", "data": {"title": "Standup"}}`, "", "")
	cliFails(t, cfg, "not trusted", "hooks", "fire", "open-meet", "--event", sample, "--dry-run")
	if fired := cliJSON[RunOutput](t, cfg, "hooks", "fire", "brief", "--event", sample, "--dry-run"); fired.Result == nil {
		t.Fatalf("an LLM hook's dry run: %+v", fired)
	}
	trustOut := cliJSON[engine.TrustOutput](t, cfg, "hooks", "trust", "brief", "--check")
	if !trustOut.Hook || trustOut.Trigger.Stream != "cal" || len(trustOut.Warnings) != 1 || !strings.Contains(trustOut.Warnings[0], "Bash") {
		t.Fatalf("hooks trust --check: %+v", trustOut)
	}
	cliSays(t, cfg, "Turned open-meet on", "hooks", "trust", "open-meet", "--yes", "--resume")
	ran := cliJSON[RunOutput](t, cfg, "hooks", "fire", "open-meet", "--event", sample, "--dry-run")
	if ran.Program == nil || !strings.Contains(ran.Program.Output, "args: --dry-run") || !strings.Contains(ran.Program.Output, `"id":"m1"`) {
		t.Fatalf("a program hook's dry run: %+v", ran.Program)
	}
	cliJSON[RunOutput](t, cfg, "hooks", "fire", "open-meet", "--event", sample)
	if runs := cliJSON[history.RunsPage](t, cfg, "runs", "open-meet").Runs; len(runs) != 1 || !runs[0].Hook || runs[0].Origin != "manual" {
		t.Fatalf("runs: %+v", runs)
	}
	if p := cliJSON[HookChange](t, cfg, "hooks", "pause", "open-meet"); *p.Enabled {
		t.Fatalf("hooks pause: %+v", p)
	}
	for _, args := range [][]string{{"hooks", "delete", "open-meet"}, {"streams", "delete", "cal"}} {
		mustCLI(t, cfg, args...)
	}
}

func TestChangesWakeTheScheduler(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	woken := func() bool {
		_, err := os.Stat(a.Layout.WakeRequest())
		_ = os.Remove(a.Layout.WakeRequest())
		return err == nil
	}
	stream := hookFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: live\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: keys}\n", "act", "true\n")
	for _, args := range [][]string{
		{"streams", "add", "keys", "--from", stream},
		{"hooks", "add", "on-key", "--from", program},
		{"hooks", "trust", "on-key", "--yes", "--resume"},
		{"settings", "set", "hooks.on-key.rate", "10"},
	} {
		if out, err := cli(t, cfg, args...); err != nil || !woken() {
			t.Errorf("%v didn't wake the scheduler: %v %s", args, err, out)
		}
	}
	for _, args := range [][]string{{"hooks", "list"}, {"setup", "--json"}} {
		if out, err := cli(t, cfg, args...); err != nil || woken() {
			t.Errorf("%v woke the scheduler: %v %s", args, err, out)
		}
	}
}

func TestHooksSayTheirStreamsLabels(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	stream := hookFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: live\n"+
		"events:\n  key.home: Home key pressed\n  key.end: End key pressed\n", "watch", "true\n")
	cliJSON[StreamChange](t, cfg, "streams", "add", "nav-keys", "--from", stream)
	pgup := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: nav-keys, type: key.pgup}\n", "act", "true\n")
	if out, err := cli(t, cfg, "hooks", "add", "on-pgup", "--from", pgup); err == nil ||
		!strings.Contains(out, "on.type key.pgup isn't one of the events the stream nav-keys prints") {
		t.Fatalf("a hook on an undeclared type was added: %v %s", err, out)
	}
	end := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: nav-keys, type: key.end}\n", "act", "true\n")
	cliSays(t, cfg, "It runs when End key pressed (from nav-keys).", "hooks", "add", "on-end", "--from", end)
	if w := cliJSON[StreamDetail](t, cfg, "streams", "show", "nav-keys"); len(w.Events) != 2 || strings.Join(w.Events[1].Hooks, ",") != "on-end" {
		t.Fatalf("its events: %+v", w)
	}
	fewer := hookFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: live\nevents: {key.home: Home key pressed}\n", "watch", "true\n")
	cliSays(t, cfg, "The hook on-end hears nothing", "streams", "update", "nav-keys", "--from", fewer)
	old := hookFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: poll\n", "watch", "true\n")
	cliSays(t, cfg, "Hint: it doesn't declare the events it prints", "streams", "add", "cal", "--from", old)
}

func TestSameNamedSignIns(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	stream := hookFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: poll\ninterval: 30s\nsecrets:\n  - name: token\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: dup}\n", "act", "true\n")
	cliJSON[StreamChange](t, cfg, "streams", "add", "dup", "--from", stream)
	cliJSON[HookChange](t, cfg, "hooks", "add", "meet", "--from", program)
	enginetest.AddProgram(t, a, "dup", "executable: ./prog\nwrites: false\nsecrets:\n  - name: token\n", "true\n", false)
	cliFails(t, cfg, "already a sign-in's name", "streams", "update", "dup", "--from", stream)
	cliFails(t, cfg, "--kind (program, stream)", "auth", "login", "dup")
	if out, _ := cli(t, cfg, "hooks", "trust", "meet", "--check"); !strings.Contains(out, "auth login dup --kind stream`") {
		t.Fatalf("%s", out)
	}
}
