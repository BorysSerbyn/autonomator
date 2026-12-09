//go:build unix

package cli

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

func remoteCore(t *testing.T) (here, there *engine.App, slow string) {
	t.Helper()
	there, _ = enginetest.Fixture(t, nil, nil)
	here, _ = enginetest.Fixture(t, nil, nil)
	slow = filepath.Join(t.TempDir(), "slow")
	enginetest.AddProgram(t, there, "backup", "executable: ./prog\nwrites: false\n", "while [ -f '"+slow+"' ]; do sleep 0.1; done\necho 'Copied' > \"$PA_RESULT\"\n", true)
	enginetest.AddProgram(t, here, "mine", "executable: ./prog\nwrites: false\n", "true\n", true)
	thereCfg := there.Layout.Config()
	watcher := hookFiles(t, watchers.DescriptionFile, "description: My calendar\nexecutable: ./watch\nmode: poll\ninterval: 30s\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "description: Opens Meet\nexecutable: ./act\nwrites: true\non: {watcher: cal, type: meeting.started}\n", "act", "true\n")
	for _, args := range [][]string{{"watchers", "add", "cal", "--from", watcher}, {"hooks", "add", "open-meet", "--from", program}} {
		if out, err := cli(t, thereCfg, args...); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	if err := config.SetRemote(here.Layout.Config(), "homelab", config.RemoteCore{Destination: "me@homelab", Command: product.Command}); err != nil {
		t.Fatal(err)
	}
	useTransport(t, []string{cliEnv + "=1"}, "--config", thereCfg, "serve")
	return here, there, slow
}

func keepRows(t *testing.T, here, there *engine.App, state runstatus.RemoteState, edit ...func(*engine.RemoteCache)) {
	t.Helper()
	thereCfg := there.Layout.Config()
	rows := map[string]json.RawMessage{
		"routines": cliJSON[json.RawMessage](t, thereCfg, "routines", "list"),
		"hooks":    cliJSON[json.RawMessage](t, thereCfg, "hooks", "list"),
		"watchers": cliJSON[json.RawMessage](t, thereCfg, "watchers", "list"),
	}
	c := engine.RemoteCache{Remote: runstatus.Remote{Name: "homelab", State: state}, Rows: rows}
	for _, e := range edit {
		e(&c)
	}
	if err := atomicfile.WriteJSON(here.Layout.RemoteCache("homelab"), c); err != nil {
		t.Fatal(err)
	}
}

func names[T any](rows []T, name func(T) string) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, name(r))
	}
	return out
}

func TestRemoteLists(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	keepRows(t, here, there, runstatus.RemoteUnreachable)
	routineName := func(r RoutineInfo) string { return r.Name }

	all := cliJSON[[]RoutineInfo](t, cfg, "routines", "list")
	if got := strings.Join(names(all, routineName), " "); got != "mine homelab:backup" {
		t.Fatalf("%s", got)
	}
	if r := all[1]; r.Remote != "homelab" || r.RemoteState != runstatus.RemoteUnreachable || all[0].Remote != "" {
		t.Fatalf("%+v", all)
	}
	if got := names(cliJSON[[]RoutineInfo](t, cfg, "routines", "list", "--remote", "homelab"), routineName); strings.Join(got, " ") != "homelab:backup" {
		t.Fatalf("--remote: %v", got)
	}
	if got := names(cliJSON[[]RoutineInfo](t, cfg, "routines", "list", "--local"), routineName); strings.Join(got, " ") != "mine" {
		t.Fatalf("--local: %v", got)
	}
	if got := cliJSON[[]RoutineInfo](t, cfg, "routines", "list", "--kind", "llm"); len(got) != 0 {
		t.Fatalf("programs listed as LLM routines: %+v", got)
	}
	if out, err := cli(t, cfg, "routines", "list", "--remote", "nas"); err == nil || !strings.Contains(out, `no remote "nas"`) {
		t.Fatalf("%v %s", err, out)
	}
	if out, _ := cli(t, cfg, "routines", "list"); !strings.Contains(out, "homelab:backup (last seen)") {
		t.Fatalf("%s", out)
	}
	served := startServe(t, cfg, false)
	if res := served.ask(t, "routines list", map[string]any{"kind": "all"}); res.ExitCode != 0 || strings.Contains(string(res.Output), "homelab") {
		t.Fatalf("serve gave its remotes' rows: %+v", res)
	}
	if res := served.ask(t, "routines list", map[string]any{"remote": "homelab"}); res.ExitCode == 0 {
		t.Fatalf("serve listed a remote: %+v", res)
	}
	hs := cliJSON[[]HookInfo](t, cfg, "hooks", "list")
	if len(hs) != 1 || hs[0].Name != "homelab:open-meet" || hs[0].On.Watcher != "homelab:cal" {
		t.Fatalf("%+v", hs)
	}
	ws := cliJSON[[]WatcherInfo](t, cfg, "watchers", "list", "--remote", "homelab")
	if len(ws) != 1 || ws[0].Name != "homelab:cal" || strings.Join(ws[0].Hooks, ",") != "homelab:open-meet" {
		t.Fatalf("%+v", ws)
	}
}

func TestRemoteRowsRunning(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	running := func(c *engine.RemoteCache) {
		c.Status = &runstatus.Status{Routines: []runstatus.Routine{{Name: "backup", Running: true}}, Hooks: []runstatus.Routine{{Name: "open-meet", Running: true}}}
	}
	for state, want := range map[runstatus.RemoteState]bool{runstatus.RemoteConnected: true, runstatus.RemoteUnreachable: false} {
		keepRows(t, here, there, state, running)
		r := cliJSON[[]RoutineInfo](t, cfg, "routines", "list", "--remote", "homelab")
		h := cliJSON[[]HookInfo](t, cfg, "hooks", "list", "--remote", "homelab")
		if r[0].Running != want || h[0].Running != want {
			t.Errorf("%s: routine running %v, hook running %v, want %v", state, r[0].Running, h[0].Running, want)
		}
	}
}

func TestRowActions(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg, thereCfg := here.Layout.Config(), there.Layout.Config()
	enginetest.AddProgram(t, here, "raw", "executable: ./prog\nwrites: false\nsecrets:\n  - name: raw-token\n", "true\n", false)
	enginetest.AddProgram(t, here, "daily", "executable: ./prog\nwrites: false\nschedule: \"0 9 * * *\"\n", "true\n", true)
	enginetest.AddProgram(t, there, "raw", "executable: ./prog\nwrites: false\n", "true\n", false)
	watcher := hookFiles(t, watchers.DescriptionFile, "executable: ./watch\nmode: poll\ninterval: 30s\nsecrets:\n  - name: keys-token\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {watcher: keys}\n", "act", "true\n")
	cliJSON[WatcherChange](t, cfg, "watchers", "add", "keys", "--from", watcher)
	cliJSON[HookChange](t, cfg, "hooks", "add", "press", "--from", program)
	a, err := loadTest(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	x, err := a.FindHook("press")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	run := func(c string, args ...string) {
		t.Helper()
		if out, err := cli(t, c, args...); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	run(cfg, "routines", "pause", "daily")
	rows := func() map[string]string {
		out := map[string]string{}
		for _, r := range cliJSON[[]RoutineInfo](t, cfg, "routines", "list") {
			out[r.Name] = strings.Join(r.Actions, ",")
		}
		for _, h := range cliJSON[[]HookInfo](t, cfg, "hooks", "list") {
			out[h.Name] = strings.Join(h.Actions, ",")
		}
		for _, w := range cliJSON[[]WatcherInfo](t, cfg, "watchers", "list") {
			out["watcher "+w.Name] = strings.Join(w.Actions, ",")
		}
		return out
	}
	expect := func(want map[string]string) {
		t.Helper()
		got := rows()
		for name, w := range want {
			if got[name] != w {
				t.Errorf("%s: %q, want %q", name, got[name], w)
			}
		}
	}
	status := func(readOnly bool) func(*engine.RemoteCache) {
		return func(c *engine.RemoteCache) {
			c.Hello = &remote.Hello{ReadOnly: readOnly}
			c.Status = &runstatus.Status{Routines: []runstatus.Routine{{Name: "backup", Health: runstatus.HealthError, Summary: "backup failed"}}}
		}
	}

	keepRows(t, here, there, runstatus.RemoteConnected, status(false))
	expect(map[string]string{
		"mine":                "run,dry-run,stop,pause,logs,report,edit,delete",
		"raw":                 "run,dry-run,stop,turn-on,logs,report,sign-in,edit,delete",
		"daily":               "run,dry-run,stop,turn-on,logs,report,edit,delete",
		"press":               "stop,turn-on,logs,report,fire,fire-dry-run,edit,delete",
		"homelab:backup":      "run,dry-run,stop,pause,logs",
		"homelab:raw":         "run,dry-run,stop,pause,logs",
		"homelab:open-meet":   "stop,logs,fire,fire-dry-run",
		"watcher keys":        "turn-on,sign-in,delete",
		"watcher homelab:cal": "",
	})
	if h := cliJSON[HookDetail](t, cfg, "hooks", "show", "press"); !h.Trusted || h.Enabled || h.Watcher == nil || h.Watcher.Trusted {
		t.Fatalf("not a trusted, paused hook on an untrusted watcher: %+v", h)
	}
	run(cfg, "watchers", "trust", "keys", "--yes")
	expect(map[string]string{"watcher keys": "pause,sign-in,delete"})
	run(cfg, "watchers", "pause", "keys")
	expect(map[string]string{"watcher keys": "resume,sign-in,delete"})
	theirs := cliJSON[[]RoutineInfo](t, cfg, "routines", "list", "--remote", "homelab")[0]
	hook := cliJSON[[]HookInfo](t, cfg, "hooks", "list", "--remote", "homelab")[0]
	if theirs.Health != runstatus.HealthError || theirs.Summary != "backup failed" || hook.Summary != "Paused" {
		t.Fatalf("not from the remote's status, or overwritten without an entry: %+v %+v", theirs, hook)
	}

	run(cfg, "routines", "pause", "mine")
	run(thereCfg, "routines", "pause", "backup")
	run(thereCfg, "routines", "pause", "raw")
	keepRows(t, here, there, runstatus.RemoteConnected, status(false))
	expect(map[string]string{
		"mine":           "run,dry-run,stop,resume,logs,report,edit,delete",
		"homelab:backup": "run,dry-run,stop,resume,logs",
		"homelab:raw":    "run,dry-run,stop,logs",
	})

	keepRows(t, here, there, runstatus.RemoteConnected, status(true))
	expect(map[string]string{"homelab:backup": "", "homelab:open-meet": ""})
	keepRows(t, here, there, runstatus.RemoteUnreachable, status(false))
	expect(map[string]string{"homelab:backup": "", "homelab:open-meet": ""})

	d := HookDetail{HookInfo: HookInfo{Name: "open-meet", Permissions: []engine.PermissionNeed{{By: []engine.PermissionSource{{Kind: "watcher", Name: "cal"}, {Kind: "plugin", Name: "imcp"}}}}}}
	qualify(origin{engine.RemoteView{Remote: "homelab", State: runstatus.RemoteConnected}}, &d)
	if by := d.Permissions[0].By; by[0].Name != "homelab:cal" || by[1].Name != "imcp" {
		t.Fatalf("%+v", by)
	}
}

func TestRowActionsAreCommands(t *testing.T) {
	root := NewRoot(nil)
	for _, ra := range rowActions {
		for _, path := range ra.commands {
			if c, _, err := root.Find(strings.Fields(path)); path != "" && (err != nil || commandKey(c) != path) {
				t.Errorf("%s: no command %q", ra.name, path)
			}
		}
	}
}

func TestRemoteActions(t *testing.T) {
	here, there, slow := remoteCore(t)
	cfg := here.Layout.Config()

	d := cliJSON[RoutineDetail](t, cfg, "routines", "show", "homelab:backup")
	if d.Name != "homelab:backup" || d.Remote != "homelab" || d.RemoteState != runstatus.RemoteConnected || d.Program == nil || d.Path != "" || len(d.Actions) != 0 {
		t.Fatalf("%+v", d.RoutineInfo)
	}
	if ch := cliJSON[RoutineChange](t, cfg, "routines", "pause", "homelab:backup"); ch.Routine != "homelab:backup" || *ch.Enabled {
		t.Fatalf("%+v", ch)
	}
	if d := cliJSON[RoutineDetail](t, there.Layout.Config(), "routines", "show", "backup"); d.Enabled {
		t.Fatal("not paused on the remote")
	}
	if out, err := cli(t, cfg, "routines", "resume", "homelab:backup"); err != nil || !strings.Contains(out, "Resumed homelab:backup.") {
		t.Fatalf("%v %s", err, out)
	}

	if out, err := cli(t, cfg, "stop", "homelab:backup"); err == nil || !strings.Contains(out, "homelab:backup isn't running") {
		t.Fatalf("%v %s", err, out)
	}
	dry := cliJSON[RunOutput](t, cfg, "run", "homelab:backup", "--dry-run")
	if dry.Started != nil || dry.Program == nil || !dry.Program.DryRun || dry.Kind != "program" {
		t.Fatalf("a remote dry run: %+v", dry)
	}
	if out, err := cli(t, cfg, "routines", "backfill", "homelab:backup", "--from", "2026-01-01", "--dry-run"); err == nil || !strings.Contains(out, "backup has no schedule") {
		t.Fatalf("backfill didn't reach the remote: %v %s", err, out)
	}
	if err := os.WriteFile(slow, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	started := cliJSON[RunOutput](t, cfg, "run", "homelab:backup")
	if started.Started == nil || started.Started.Routine != "homelab:backup" || started.Started.Log != "" {
		t.Fatalf("%+v", started)
	}
	enginetest.WaitOutcome(t, there, "backup", runstatus.OutcomeRunning)
	if s := cliJSON[StopOutput](t, cfg, "stop", "homelab:backup"); s.Routine != "homelab:backup" || s.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("%+v", s)
	}
	if err := os.Remove(slow); err != nil {
		t.Fatal(err)
	}
	if s := cliJSON[StartOutput](t, cfg, "start", "homelab:backup", "--dry-run"); s.Routine != "homelab:backup" || !s.DryRun {
		t.Fatalf("%+v", s)
	}
	if s := cliJSON[StartOutput](t, cfg, "start", "homelab:backup"); s.Routine != "homelab:backup" || s.DryRun {
		t.Fatalf("%+v", s)
	}
	enginetest.WaitOutcome(t, there, "backup", runstatus.OutcomeSuccess)

	first := cliJSON[history.RunsPage](t, cfg, "runs", "--remote", "homelab", "--limit", "1")
	if len(first.Runs) != 1 || !first.More || first.Next != first.Runs[0].ID || !strings.HasPrefix(first.Next, "homelab:backup/") || first.Runs[0].Routine != "homelab:backup" {
		t.Fatalf("%+v", first)
	}
	second := cliJSON[history.RunsPage](t, cfg, "runs", "homelab:backup", "--limit", "1", "--before", first.Next)
	if len(second.Runs) != 1 || second.More || second.Runs[0].ID == first.Next || !strings.HasPrefix(second.Runs[0].ID, "homelab:") {
		t.Fatalf("%+v", second)
	}
	if out, err := cli(t, cfg, "runs", "--remote", "homelab", "--before", "nas:backup/2026-01-01T000000"); err == nil || !strings.Contains(out, "is on nas, not on homelab") {
		t.Fatalf("%v %s", err, out)
	}
	if out, err := cli(t, cfg, "runs", "homelab:backup", "--remote", "nas"); err == nil || !strings.Contains(out, "not --remote nas") {
		t.Fatalf("%v %s", err, out)
	}
	if mine := cliJSON[history.RunsPage](t, cfg, "runs"); len(mine.Runs) != 0 {
		t.Fatalf("a remote's runs listed as mine: %+v", mine)
	}
	if e := cliJSON[history.Entry](t, cfg, "runs", "show", second.Runs[0].ID); e.ID != second.Runs[0].ID || e.Routine != "homelab:backup" || e.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("%+v", e)
	}

	zipPath := filepath.Join(t.TempDir(), "backup.zip")
	logs := cliJSON[LogsOutput](t, cfg, "routines", "logs", "homelab:backup", "--out", zipPath)
	if logs.Path != zipPath || logs.Name != "homelab:backup" || len(logs.Runs) != 2 || !strings.HasPrefix(logs.Runs[0], "homelab:backup/") {
		t.Fatalf("%+v", logs)
	}
	if z, err := zip.OpenReader(zipPath); err != nil || len(z.File) == 0 {
		t.Fatalf("the zip: %v", err)
	} else {
		_ = z.Close()
	}

	if w := cliJSON[WatcherDetail](t, cfg, "watchers", "show", "homelab:cal"); w.Name != "homelab:cal" || len(w.Hooks) != 1 || w.Hooks[0] != "homelab:open-meet" {
		t.Fatalf("%+v", w)
	}
	if h := cliJSON[HookDetail](t, cfg, "hooks", "show", "homelab:open-meet"); h.Name != "homelab:open-meet" || h.Watcher == nil || h.Watcher.Name != "homelab:cal" {
		t.Fatalf("%+v", h)
	}
	if out, err := cli(t, cfg, "hooks", "resume", "homelab:open-meet"); err == nil || !strings.Contains(out, "homelab:open-meet isn't trusted, so it can't be resumed from another core") {
		t.Fatalf("%v %s", err, out)
	}
	if out, err := cli(t, cfg, "hooks", "pause", "homelab:open-meet"); err != nil || !strings.Contains(out, "Paused homelab:open-meet.") {
		t.Fatalf("%v %s", err, out)
	}
	sample := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(sample, []byte(`{"id":"1","type":"meeting.started"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := cli(t, cfg, "hooks", "fire", "homelab:open-meet", "--event", sample, "--dry-run"); err == nil || !strings.Contains(out, "homelab:") || !strings.Contains(out, "not trusted") {
		t.Fatalf("%v %s", err, out)
	}

	want := "done on the remote, on homelab: `" + product.Command + " routines trust backup --yes`"
	if out, err := cli(t, cfg, "routines", "trust", "homelab:backup", "--yes"); err == nil || !strings.Contains(out, want) {
		t.Fatalf("%v %s", err, out)
	}
	if out, err := cli(t, cfg, "watchers", "trust", "homelab:cal", "--yes"); err == nil || !strings.Contains(out, "done on the remote") {
		t.Fatalf("%v %s", err, out)
	}
	if out, err := cli(t, cfg, "routines", "show", "nas:backup"); err == nil || !strings.Contains(out, `no remote "nas"`) {
		t.Fatalf("%v %s", err, out)
	}
}
