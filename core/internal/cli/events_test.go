//go:build unix

package cli

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

func routineFiles(t *testing.T, file, source, exe, body string) string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		must(t, os.WriteFile(filepath.Join(dir, exe), []byte("#!/bin/sh\n"+body), 0o755))
	}
	path := filepath.Join(dir, file)
	must(t, os.WriteFile(path, []byte(source), 0o600))
	return path
}

func TestRoutinesOnEvents(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	stream := routineFiles(t, streams.File, "description: My calendar\nexecutable: ./watch\nmode: poll\ninterval: 30s\n", "watch", "true\n")
	program := routineFiles(t, "routine.yaml", "description: Opens Meet\nexecutable: ./act\nwrites: true\n"+
		"on: {stream: cal, type: meeting.started}\nstaleness: 2m\n", "act", "echo \"args: $*\"\ncat\n")
	prompt := routineFiles(t, "brief.prompt", "---\ndescription: Briefs me\nautonomator.on: {stream: cal, type: meeting.started}\nautonomator.outcome: {done: I have my brief, nothingToDo: []}\n"+
		"autonomator.builtinTools: [Bash]\n---\nBrief me on {{event.data.title}}.\n", "", "")

	if w := cliJSON[map[string]any](t, cfg, "streams", "add", "cal", "--from", stream); w["enabled"] != true || w["name"] != "cal" {
		t.Fatalf("%+v", w)
	}
	if review := cliJSON[map[string]any](t, cfg, "streams", "trust", "cal", "--check"); review["trusted"] != false || review["name"] != "cal" {
		t.Fatalf("streams trust --check: %v", review)
	}
	cliSays(t, cfg, "Trusted cal", "streams", "trust", "cal", "--yes")
	if added := cliJSON[Change](t, cfg, "hooks", "add", "open-meet", "--from", program); *added.Enabled {
		t.Fatalf("%+v", added)
	}
	cliSays(t, cfg, "off and not trusted", "hooks", "add", "brief", "--from", prompt)
	list := slices.DeleteFunc(cliJSON[[]views.HookView](t, cfg, "automations", "list"), func(v views.HookView) bool { return v.Section != "hooks" })
	if len(list) != 2 || list[1].Called != "program" || list[1].On.Type != "meeting.started" || list[1].Staleness != "2m" || list[1].Enabled || list[1].Trusted || list[1].Section != "hooks" {
		t.Fatalf("automations list: %+v", list)
	}
	if routines := cliJSON[[]views.HookView](t, cfg, "routines", "list"); len(routines) != 1 || routines[0].Section != "routines" || routines[0].Icon != "clock" {
		t.Fatalf("automations list: %+v", routines)
	}

	sample := routineFiles(t, "sample.json", `{"id": "m1", "type": "meeting.started", "data": {"title": "Standup"}}`, "", "")
	cliFails(t, cfg, "not trusted", "hooks", "fire", "open-meet", "--event", sample, "--dry-run")
	cliFails(t, cfg, "give the sample event", "hooks", "fire", "open-meet", "--dry-run")
	cliFails(t, cfg, "automations fire open-meet --event", "run", "open-meet", "--dry-run")
	if fired := cliJSON[RunOutput](t, cfg, "hooks", "fire", "brief", "--event", sample, "--dry-run"); fired.Result == nil {
		t.Fatalf("a prompt's dry run with an event: %+v", fired)
	}
	trustOut := cliJSON[views.HookView](t, cfg, "hooks", "trust", "brief", "--check")
	if trustOut.On == nil || trustOut.On.Stream != "cal" || len(trustOut.Warnings) != 1 || !strings.Contains(trustOut.Warnings[0], "Bash") {
		t.Fatalf("automations trust --check: %+v", trustOut)
	}
	cliSays(t, cfg, "Turned open-meet on", "hooks", "trust", "open-meet", "--yes", "--resume")
	ran := cliJSON[RunOutput](t, cfg, "hooks", "fire", "open-meet", "--event", sample, "--dry-run")
	if ran.Program == nil || !strings.Contains(ran.Program.Output, "args: --dry-run") || !strings.Contains(ran.Program.Output, `"id":"m1"`) {
		t.Fatalf("a program's dry run with an event: %+v", ran.Program)
	}
	cliJSON[RunOutput](t, cfg, "hooks", "fire", "open-meet", "--event", sample)
	if runs := cliJSON[history.RunsPage](t, cfg, "runs", "open-meet").Runs; len(runs) != 1 || runs[0].Origin != "manual" {
		t.Fatalf("runs: %+v", runs)
	}
	if p := cliJSON[Change](t, cfg, "hooks", "pause", "open-meet"); *p.Enabled {
		t.Fatalf("automations pause: %+v", p)
	}
	for _, args := range [][]string{{"hooks", "delete", "open-meet"}, {"streams", "delete", "cal"}} {
		mustCLI(t, cfg, args...)
	}
}

func TestChangesTellTheDaemon(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.AddStream(t, a, "keys", "executable: ./watch\nmode: live\n", "true\n", false)
	enginetest.AddHook(t, a, "on-key", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: keys}\n", "true\n", false)
	enginetest.StopDaemon(cfg)
	told := listening(t, a.Layout.DaemonSocket().Path)
	woken := func() bool { return told() > 0 }
	for _, args := range [][]string{
		{"hooks", "trust", "on-key", "--yes", "--resume"},
		{"settings", "set", "hooks.on-key.rate", "10"},
	} {
		if out, err := cli(t, cfg, args...); err != nil || !woken() {
			t.Errorf("%v didn't wake the daemon: %v %s", args, err, out)
		}
	}
	for _, args := range [][]string{{"routines", "list"}, {"setup", "--json"}} {
		if out, err := cli(t, cfg, args...); err != nil || woken() {
			t.Errorf("%v woke the daemon: %v %s", args, err, out)
		}
	}
}

func TestWithTheDaemonDownAChangeSaysSoAndChangesNothing(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	stream := routineFiles(t, streams.File, "executable: ./watch\nmode: live\n", "watch", "true\n")
	program := routineFiles(t, "routine.yaml", "executable: ./act\nwrites: false\n", "act", "true\n")
	for _, args := range [][]string{
		{"streams", "add", "keys", "--from", stream},
		{"hooks", "add", "on-key", "--from", program},
		{"routines", "create", "brief", "--source", "---\nautonomator.outcome: {done: d, nothingToDo: []}\n---\nGo.\n"},
		{"settings", "set", "llm.backend", "api"},
		{"plugins", "add", "notes", "--command", "/bin/true"},
		{"streams", "delete", "keys"},
	} {
		cliFails(t, cfg, "the daemon isn't running", args...)
	}
	for _, dir := range []string{"automations", "streams", "config.yaml"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(cfg), dir)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("a change was written with the daemon down: %s %v", dir, err)
		}
	}
}

func listening(t *testing.T, path string) (told func() int) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	asked := make(chan string, 100)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				conn := serve.NewConn(c, c, serve.MaxRequest)
				_ = conn.Send(map[string]any{"type": "hello", "hello": serve.Hello{Protocol: serve.Protocol}})
				var req serve.Request
				for conn.Receive(&req) == nil {
					asked <- req.Command
					_ = conn.Send(map[string]any{"type": "response", "response": serve.Response{ID: req.ID, Output: []byte("null")}})
				}
			}()
		}
	}()
	return func() int {
		n := 0
		for {
			select {
			case command := <-asked:
				if command == "changed" {
					n++
				}
			default:
				return n
			}
		}
	}
}

func TestRoutinesSayTheirStreamsLabels(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	stream := routineFiles(t, streams.File, "executable: ./watch\nmode: live\n"+
		"events:\n  key.home: Home key pressed\n  key.end: End key pressed\n", "watch", "true\n")
	cliJSON[Change](t, cfg, "streams", "add", "nav-keys", "--from", stream)
	pgup := routineFiles(t, "routine.yaml", "executable: ./act\nwrites: false\non: {stream: nav-keys, type: key.pgup}\n", "act", "true\n")
	if out, err := cli(t, cfg, "hooks", "add", "on-pgup", "--from", pgup); err == nil ||
		!strings.Contains(out, "on.type key.pgup isn't one of the events the stream nav-keys prints") {
		t.Fatalf("a routine on an undeclared type was added: %v %s", err, out)
	}
	end := routineFiles(t, "routine.yaml", "executable: ./act\nwrites: false\non: {stream: nav-keys, type: key.end}\n", "act", "true\n")
	cliSays(t, cfg, "It runs when End key pressed (from nav-keys).", "hooks", "add", "on-end", "--from", end)
	if w := cliJSON[views.StreamView](t, cfg, "streams", "show", "nav-keys"); len(w.Events) != 2 || strings.Join(w.Events[1].Hooks, ",") != "on-end" {
		t.Fatalf("its events: %+v", w)
	}
	fewer := routineFiles(t, streams.File, "executable: ./watch\nmode: live\nevents: {key.home: Home key pressed}\n", "watch", "true\n")
	cliSays(t, cfg, "The hook on-end hears nothing", "streams", "update", "nav-keys", "--from", fewer)
	old := routineFiles(t, streams.File, "executable: ./watch\nmode: poll\n", "watch", "true\n")
	cliSays(t, cfg, "Hint: it doesn't declare the events it prints", "streams", "add", "cal", "--from", old)
}

func TestWhatHasSecretsCantTakeASignInsName(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	stream := routineFiles(t, streams.File, "executable: ./watch\nmode: poll\ninterval: 30s\nsecrets:\n  - name: token\n", "watch", "true\n")
	enginetest.Daemon(t, a.Layout.Config())
	cliFails(t, a.Layout.Config(), "already a sign-in's name", "streams", "add", "api", "--from", stream)
}
