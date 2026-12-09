//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// hookFiles writes a file and, when body isn't empty, an executable named
// exe beside it; it returns the file's path.
func hookFiles(t *testing.T, file, source, exe, body string) string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, exe), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, file)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A hook and its watcher, from adding them to deleting them: hooks are named
// explicitly, never among routines, and fire with a sample event.
func TestHookCommands(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	watcher := hookFiles(t, watchers.DescriptionFile, "description: My calendar\nexecutable: ./watch\nmode: poll\ninterval: 30s\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "description: Opens Meet\nexecutable: ./act\nwrites: true\n"+
		"on: {watcher: cal, type: meeting.started}\nstaleness: 2m\n", "act", "echo \"args: $*\"\ncat\n")
	prompt := hookFiles(t, "brief.prompt", "---\ndescription: Briefs me\nautonomator.on: {watcher: cal, type: meeting.started}\nautonomator.outcome: {done: I have my brief, nothingToDo: []}\n"+
		"autonomator.builtinTools: [Bash]\n---\nBrief me on {{event.data.title}}.\n", "", "")

	// Watchers: added from a path only; it runs once trusted.
	if out, err := cli(t, cfg, "watchers", "add", "cal", "--from", "-"); err == nil {
		t.Fatalf("added a watcher from stdin: %s", out)
	}
	w := cliJSON[WatcherChange](t, cfg, "watchers", "add", "cal", "--from", watcher)
	if w.Watcher != "cal" || w.Enabled == nil || !*w.Enabled {
		t.Fatalf("%+v", w)
	}
	review := cliJSON[WatcherTrustOutput](t, cfg, "watchers", "trust", "cal", "--check")
	if review.Trusted || review.Program.Checksum == "" || review.Mode != "poll" {
		t.Fatalf("%+v", review)
	}
	if out, err := cli(t, cfg, "watchers", "trust", "cal", "--yes"); err != nil || !strings.Contains(out, "Trusted cal") {
		t.Fatalf("watchers trust: %v %s", err, out)
	}

	// Hooks: added off and untrusted, from a path only.
	added := cliJSON[HookChange](t, cfg, "hooks", "add", "open-meet", "--from", program)
	if added.Kind != "program" || added.Enabled == nil || *added.Enabled {
		t.Fatalf("%+v", added)
	}
	// Like routines create, it refuses servers and tools that don't exist.
	bogus := filepath.Join(t.TempDir(), "bogus.prompt")
	if err := os.WriteFile(bogus, []byte("---\nautonomator.on: {watcher: cal}\nautonomator.servers: [nowhere]\nautonomator.outcome: {done: I have my brief, nothingToDo: []}\n---\nHi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := cli(t, cfg, "hooks", "add", "bogus", "--from", bogus); err == nil || !strings.Contains(out, "no installed plugin or server provides") {
		t.Fatalf("a hook with an unknown server was added: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "hooks", "add", "brief", "--from", prompt); err != nil || !strings.Contains(out, "off and not trusted") {
		t.Fatalf("hooks add: %v %s", err, out)
	}
	// An LLM hook has memories of its own ({{> memories}} reads them); a
	// program hook doesn't.
	if out, err := cli(t, cfg, "memory", "add", "--routine", "brief", "Standups are in room 4"); err != nil {
		t.Fatalf("memory add for an LLM hook: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "memory", "list", "--routine", "brief"); err != nil || !strings.Contains(out, "room 4") {
		t.Fatalf("memory list for an LLM hook: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "memory", "add", "--routine", "open-meet", "x"); err == nil || !strings.Contains(out, "program hook") {
		t.Fatalf("memory add for a program hook: %v %s", err, out)
	}
	// Names are unique across routines, programs, hooks and watchers.
	for _, args := range [][]string{
		{"hooks", "add", "standup", "--from", prompt},
		{"hooks", "add", "cal", "--from", prompt},
		{"watchers", "add", "open-meet", "--from", watcher},
		{"routines", "create", "brief", "--source", "Go."},
	} {
		if out, err := cli(t, cfg, args...); err == nil || !strings.Contains(out, "already exists") {
			t.Errorf("%v took a name in use: %v %s", args, err, out)
		}
	}

	// Never among routines, even with --kind all.
	for _, kind := range []string{"llm", "all", "program"} {
		for _, r := range cliJSON[[]RoutineInfo](t, cfg, "routines", "list", "--kind", kind) {
			if r.Name == "open-meet" || r.Name == "brief" {
				t.Fatalf("a hook is among routines (--kind %s)", kind)
			}
		}
	}
	list := cliJSON[[]HookInfo](t, cfg, "hooks", "list")
	if len(list) != 2 || list[0].Name != "brief" || list[0].Kind != "" || list[1].Kind != "program" || list[1].On.Type != "meeting.started" ||
		list[1].Staleness != "2m" || list[1].Rate != 60 || list[1].Enabled || list[1].Trusted {
		t.Fatalf("hooks list: %+v", list)
	}
	if brief := cliJSON[HookDetail](t, cfg, "hooks", "show", "brief"); strings.Join(brief.BuiltinTools, ",") != "Bash" {
		t.Fatalf("an LLM hook's built-in tools: %+v", brief.BuiltinTools)
	}
	show := cliJSON[HookDetail](t, cfg, "hooks", "show", "open-meet")
	if len(show.BuiltinTools) != 0 || show.Watcher == nil || !show.Watcher.Trusted || show.Watcher.Interval != "30s" || len(show.Watcher.Hooks) != 2 || !strings.Contains(show.Source, "meeting.started") {
		t.Fatalf("hooks show: %+v %+v", show, show.Watcher)
	}

	// A routine's commands say what it is.
	if out, err := cli(t, cfg, "run", "open-meet"); err == nil || !strings.Contains(out, "open-meet is a hook") {
		t.Fatalf("run on a hook: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "routines", "show", "open-meet"); err == nil || !strings.Contains(out, "hooks show open-meet") {
		t.Fatalf("routines show on a hook: %v %s", err, out)
	}

	// Trying it out: a sample event; a program hook needs trust even for a dry run.
	sample := hookFiles(t, "sample.json", `{"id": "m1", "type": "meeting.started", "data": {"title": "Standup"}}`, "", "")
	if out, err := cli(t, cfg, "hooks", "fire", "open-meet", "--event", sample, "--dry-run"); err == nil || !strings.Contains(out, "not trusted") {
		t.Fatalf("an untrusted program hook fired: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "hooks", "fire", "open-meet", "--event", sample, "--dry-run", "--detach"); err == nil || !strings.Contains(out, "not trusted") {
		t.Fatalf("an untrusted program hook was started: %v %s", err, out)
	}
	fired := cliJSON[RunOutput](t, cfg, "hooks", "fire", "brief", "--event", sample, "--dry-run")
	if fired.Result == nil || fired.Kind != "" {
		t.Fatalf("an LLM hook's dry run: %+v", fired)
	}
	if _, err := cli(t, cfg, "hooks", "fire", "brief", "--dry-run"); err == nil {
		t.Fatal("fired without an event")
	}
	if out, err := cli(t, cfg, "hooks", "fire", "brief", "--event-json", `{"type": "x"}`, "--dry-run"); err == nil || !strings.Contains(out, "needs an id") {
		t.Fatalf("a sample without an id: %v %s", err, out)
	}

	// Trust: what it acts on, its watcher, and a warning for an LLM hook that writes.
	trustOut := cliJSON[TrustOutput](t, cfg, "hooks", "trust", "brief", "--check")
	if !trustOut.Hook || trustOut.Trigger == nil || trustOut.Trigger.Watcher != "cal" || trustOut.Watcher == nil || !trustOut.Watcher.Trusted ||
		len(trustOut.Warnings) != 1 || !strings.Contains(trustOut.Warnings[0], "Bash") {
		t.Fatalf("hooks trust --check: %+v", trustOut)
	}
	// A program hook's review is what it runs, not an LLM routine's surface.
	progReview := cliJSON[TrustOutput](t, cfg, "hooks", "trust", "open-meet", "--check")
	if progReview.Program == nil || progReview.Program.Checksum == "" {
		t.Fatalf("a program hook's review lacks what it runs: %+v", progReview)
	}
	if out, _ := cli(t, cfg, "hooks", "trust", "open-meet", "--check"); !strings.Contains(out, "sha-256") || strings.Contains(out, "can reach") {
		t.Fatalf("a program hook's review: %s", out)
	}
	if out, err := cli(t, cfg, "hooks", "trust", "open-meet", "--yes", "--resume"); err != nil || !strings.Contains(out, "Turned open-meet on") {
		t.Fatalf("hooks trust --resume: %v %s", err, out)
	}
	ran := cliJSON[RunOutput](t, cfg, "hooks", "fire", "open-meet", "--event", sample, "--dry-run")
	if ran.Program == nil || !strings.Contains(ran.Program.Output, "args: --dry-run") || !strings.Contains(ran.Program.Output, `"id":"m1"`) {
		t.Fatalf("a program hook's dry run: %+v", ran.Program)
	}
	ran = cliJSON[RunOutput](t, cfg, "hooks", "fire", "open-meet", "--event", sample)
	runs := cliJSON[history.RunsPage](t, cfg, "runs", "open-meet").Runs
	if len(runs) != 1 || !runs[0].Hook || runs[0].Trigger != "manual" || runs[0].Kind != "program" {
		t.Fatalf("runs: %+v", runs)
	}
	status := cliJSON[runstatus.Status](t, cfg, "status")
	if len(status.Hooks) != 2 {
		t.Fatalf("status hooks: %+v", status.Hooks)
	}
	for _, r := range status.Routines {
		if r.Name == "open-meet" || r.Name == "brief" {
			t.Fatalf("a hook among run status's routines: %+v", status.Routines)
		}
	}

	// Pausing, by its own command or a routine's: it's found by name.
	if p := cliJSON[HookChange](t, cfg, "hooks", "pause", "open-meet"); p.Enabled == nil || *p.Enabled {
		t.Fatalf("hooks pause: %+v", p)
	}
	if r := cliJSON[RoutineChange](t, cfg, "routines", "resume", "open-meet"); !r.Hook || r.Enabled == nil || !*r.Enabled {
		t.Fatalf("routines resume on a hook: %+v", r)
	}
	if out, err := cli(t, cfg, "settings", "set", "hooks.open-meet.rate", "5"); err != nil {
		t.Fatalf("a hook's setting: %v %s", err, out)
	}
	for _, s := range cliJSON[[]settings.State](t, cfg, "settings", "list", "--scope", "app") {
		if strings.HasPrefix(s.Key, "hooks.") || strings.HasPrefix(s.Key, "watchers.") {
			t.Fatalf("a hook's setting among the app's: %s", s.Key)
		}
	}
	mine := cliJSON[[]settings.State](t, cfg, "settings", "list", "--routine", "open-meet")
	if len(mine) == 0 || !strings.HasPrefix(mine[0].Key, "hooks.open-meet.") {
		t.Fatalf("settings list --routine on a hook: %+v", mine)
	}
	if p := cliJSON[WatcherChange](t, cfg, "watchers", "pause", "cal"); p.Enabled == nil || *p.Enabled {
		t.Fatalf("watchers pause: %+v", p)
	}

	// Deleting.
	if out, err := cli(t, cfg, "hooks", "delete", "open-meet"); err != nil {
		t.Fatalf("hooks delete: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "watchers", "delete", "cal"); err != nil {
		t.Fatalf("watchers delete: %v %s", err, out)
	}
	if got := cliJSON[[]HookInfo](t, cfg, "hooks", "list"); len(got) != 1 || got[0].Problem == "" {
		t.Fatalf("after deleting: %+v", got)
	}
}

// Through the MCP server Claude may list, show, fire (dry runs too), pause
// and stop hooks and watchers, but never add or trust one.
func TestHooksOverMCP(t *testing.T) {
	tools := toolMap(testServer(t, false))
	for _, name := range []string{"hooks_list", "hooks_show", "hooks_fire", "hooks_fire_dry_run", "hooks_pause", "hooks_resume", "stop",
		"watchers_list", "watchers_show", "watchers_pause", "watchers_resume"} {
		if _, ok := tools[name]; !ok {
			t.Errorf("missing tool %s", name)
		}
	}
	for _, name := range []string{"hooks_add", "hooks_update", "hooks_trust", "watchers_add", "watchers_update", "watchers_trust"} {
		if _, ok := tools[name]; ok {
			t.Errorf("%s is served over MCP", name)
		}
	}
	fire := tools["hooks_fire"].tool.InputSchema.(map[string]any)["properties"].(map[string]any)
	if _, ok := fire["event"]; ok {
		t.Error("hooks_fire reads a local file over MCP")
	}
	argv, stdin, _ := tools["hooks_fire"].argv("/c.yaml", map[string]any{"hook": "x", "event_json": `{"id":"1","type":"t"}`})
	if !strings.Contains(strings.Join(argv, " "), "--event=-") || !strings.Contains(stdin, `"id":"1"`) {
		t.Fatalf("hooks_fire's event isn't sent on stdin: %v %q", argv, stdin)
	}
}

// A command that changes what the scheduler runs wakes it (it makes a pass
// within about a second); one that only reads doesn't.
func TestChangesWakeTheScheduler(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	woken := func() bool {
		_, err := os.Stat(a.Layout.WakeRequest())
		_ = os.Remove(a.Layout.WakeRequest())
		return err == nil
	}
	watcher := hookFiles(t, watchers.DescriptionFile, "executable: ./watch\nmode: stream\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {watcher: keys}\n", "act", "true\n")
	for _, args := range [][]string{
		{"watchers", "add", "keys", "--from", watcher},
		{"hooks", "add", "on-key", "--from", program},
		{"hooks", "trust", "on-key", "--yes", "--resume"},
		{"hooks", "pause", "on-key"},
		{"watchers", "pause", "keys"},
		{"routines", "pause", "standup"},
		{"settings", "set", "hooks.on-key.rate", "10"},
	} {
		if out, err := cli(t, cfg, args...); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		if !woken() {
			t.Errorf("%v didn't wake the scheduler", args)
		}
	}
	for _, args := range [][]string{{"hooks", "list"}, {"watchers", "show", "keys"}, {"hooks", "trust", "on-key", "--check"}, {"setup", "--json"}} {
		if out, err := cli(t, cfg, args...); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
		if woken() {
			t.Errorf("%v woke the scheduler", args)
		}
	}
}

// A watcher declares the events it prints; a hook picks its type from them
// and every command says the label: "When End key pressed (from nav-keys)".
// A watcher declaring none gets a hint, never a problem.
func TestHooksSayTheirWatchersLabels(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	watcher := hookFiles(t, watchers.DescriptionFile, "description: Navigation keys\nexecutable: ./watch\nmode: stream\n"+
		"events:\n  key.home: Home key pressed\n  key.end: End key pressed\n", "watch", "true\n")
	if out, err := cli(t, cfg, "watchers", "add", "nav-keys", "--from", watcher); err != nil || strings.Contains(out, "Hint") {
		t.Fatalf("watchers add: %v %s", err, out)
	}
	pgup := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {watcher: nav-keys, type: key.pgup}\n", "act", "true\n")
	if out, err := cli(t, cfg, "hooks", "add", "on-pgup", "--from", pgup); err == nil ||
		!strings.Contains(out, "on.type key.pgup isn't one of the events the watcher nav-keys prints") {
		t.Fatalf("a hook on an undeclared type was added: %v %s", err, out)
	}
	end := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {watcher: nav-keys, type: key.end}\n", "act", "true\n")
	if out, err := cli(t, cfg, "hooks", "add", "on-end", "--from", end); err != nil ||
		!strings.Contains(out, "It runs when End key pressed (from nav-keys).") {
		t.Fatalf("hooks add: %v %s", err, out)
	}
	if out, err := cli(t, cfg, "hooks", "list"); err != nil || !strings.Contains(out, "When End key pressed (from nav-keys)") {
		t.Fatalf("hooks list: %v %s", err, out)
	}
	rows := cliJSON[[]HookInfo](t, cfg, "hooks", "list")
	if len(rows) != 1 || rows[0].On.Label != "End key pressed" {
		t.Fatalf("%+v", rows)
	}
	review := cliJSON[TrustOutput](t, cfg, "hooks", "trust", "on-end", "--check")
	if review.On == nil || review.On.Label != "End key pressed" || review.Watcher == nil || len(review.Watcher.Events) != 2 {
		t.Fatalf("its review: %+v", review)
	}
	if out, _ := cli(t, cfg, "hooks", "trust", "on-end", "--check"); !strings.Contains(out, "it runs when End key pressed (from nav-keys)") ||
		!strings.Contains(out, "key.end: End key pressed") {
		t.Fatalf("its review: %s", out)
	}
	w := cliJSON[WatcherDetail](t, cfg, "watchers", "show", "nav-keys")
	if len(w.Events) != 2 || w.Events[1].Label != "End key pressed" || strings.Join(w.Events[1].Hooks, ",") != "on-end" ||
		len(w.Events[0].Hooks) != 0 || w.Hint != "" {
		t.Fatalf("its events: %+v", w)
	}
	if out, _ := cli(t, cfg, "watchers", "show", "nav-keys"); !strings.Contains(out, "key.end: End key pressed (on-end)") {
		t.Fatalf("watchers show: %s", out)
	}

	// It drops key.end: updating it says the hook hears nothing.
	fewer := hookFiles(t, watchers.DescriptionFile, "executable: ./watch\nmode: stream\nevents: {key.home: Home key pressed}\n", "watch", "true\n")
	if out, err := cli(t, cfg, "watchers", "update", "nav-keys", "--from", fewer); err != nil || !strings.Contains(out, "The hook on-end hears nothing") {
		t.Fatalf("watchers update: %v %s", err, out)
	}

	// One written before watchers declared their events: a hint.
	old := hookFiles(t, watchers.DescriptionFile, "executable: ./watch\nmode: poll\n", "watch", "true\n")
	if out, err := cli(t, cfg, "watchers", "add", "cal", "--from", old); err != nil || !strings.Contains(out, "Hint: it doesn't declare the events it prints") {
		t.Fatalf("watchers add: %v %s", err, out)
	}
	if d := cliJSON[WatcherDetail](t, cfg, "watchers", "show", "cal"); d.Hint == "" || d.Events != nil {
		t.Fatalf("%+v", d)
	}
}

func TestSameNamedSignIns(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	watcher := hookFiles(t, watchers.DescriptionFile, "executable: ./watch\nmode: poll\ninterval: 30s\nsecrets:\n  - name: token\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {watcher: dup}\n", "act", "true\n")
	cliJSON[WatcherChange](t, cfg, "watchers", "add", "dup", "--from", watcher)
	cliJSON[HookChange](t, cfg, "hooks", "add", "meet", "--from", program)
	enginetest.AddProgram(t, a, "dup", "executable: ./prog\nwrites: false\nsecrets:\n  - name: token\n", "true\n", false)
	if out, err := cli(t, cfg, "watchers", "update", "dup", "--from", watcher); err == nil || !strings.Contains(out, "already a sign-in's name") {
		t.Fatalf("%v %s", err, out)
	}
	for range 5 {
		a, err := loadTest(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		if kinds := strings.Join(a.SignIns().Kinds("dup"), ","); kinds != "program,watcher" {
			t.Fatalf("%s", kinds)
		}
		if s, ok := a.SignIns().FindOf("dup", "watcher"); !ok || s.Kind != "watcher" {
			t.Fatalf("%+v", s)
		}
	}
	if out, err := cli(t, cfg, "auth", "login", "dup"); err == nil || !strings.Contains(out, "--kind (program, watcher)") {
		t.Fatalf("%v %s", err, out)
	}
	review := cliJSON[TrustOutput](t, cfg, "hooks", "trust", "meet", "--check")
	if !slices.Equal(review.SignIns, []engine.SignInNeed{{Name: "dup", Kind: "watcher"}}) {
		t.Fatalf("%+v", review.SignIns)
	}
	if out, _ := cli(t, cfg, "hooks", "trust", "meet", "--check"); !strings.Contains(out, "auth login dup --kind watcher`") {
		t.Fatalf("%s", out)
	}
}
