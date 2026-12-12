//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func remoteCore(t *testing.T) (here, there *engine.App, slow string) {
	t.Helper()
	there, _ = enginetest.Fixture(t, nil, nil)
	here, _ = enginetest.Fixture(t, nil, nil)
	slow = filepath.Join(t.TempDir(), "slow")
	enginetest.AddProgram(t, there, "backup", "executable: ./prog\nwrites: false\n", "while [ -f '"+slow+"' ]; do sleep 0.1; done\necho 'Copied' > \"$PA_RESULT\"\n", true)
	enginetest.AddProgram(t, here, "mine", "executable: ./prog\nwrites: false\n", "true\n", true)
	thereCfg := there.Layout.Config()
	stream := hookFiles(t, streams.DescriptionFile, "description: My calendar\nexecutable: ./watch\nmode: poll\ninterval: 30s\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "description: Opens Meet\nexecutable: ./act\nwrites: true\non: {stream: cal, type: meeting.started}\n", "act", "true\n")
	for _, args := range [][]string{{"streams", "add", "cal", "--from", stream}, {"hooks", "add", "open-meet", "--from", program}} {
		mustCLI(t, thereCfg, args...)
	}
	must(t, config.SetRemote(here.Layout.Config(), "homelab", config.RemoteCore{Destination: "me@homelab", Command: product.Command}))
	useTransport(t, []string{cliEnv + "=1"}, "--config", thereCfg, "serve")
	return here, there, slow
}

func keepRows(t *testing.T, here, there *engine.App, state runstatus.RemoteState, edit ...func(*engine.RemoteCache)) {
	t.Helper()
	thereCfg := there.Layout.Config()
	rows := map[string]json.RawMessage{
		"routines": cliJSON[json.RawMessage](t, thereCfg, "routines", "list"),
		"hooks":    cliJSON[json.RawMessage](t, thereCfg, "hooks", "list"),
		"streams":  cliJSON[json.RawMessage](t, thereCfg, "streams", "list"),
	}
	c := engine.RemoteCache{Remote: runstatus.Remote{Name: "homelab", State: state}, Rows: rows}
	for _, e := range edit {
		e(&c)
	}
	must(t, atomicfile.WriteJSON(here.Layout.RemoteCache("homelab"), c))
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
	routineName := func(r engine.HookView) string { return r.Name }
	keepRows(t, here, there, runstatus.RemoteUnreachable)
	all := cliJSON[[]engine.HookView](t, cfg, "routines", "list")
	if got := strings.Join(names(all, routineName), " "); got != "mine homelab:backup" || all[1].RemoteState != runstatus.RemoteUnreachable {
		t.Fatalf("%+v", all)
	}
	if got := names(cliJSON[[]engine.HookView](t, cfg, "routines", "list", "--local"), routineName); strings.Join(got, " ") != "mine" {
		t.Fatalf("--local: %v", got)
	}
	cliFails(t, cfg, `no remote "nas"`, "routines", "list", "--remote", "nas")
	if out, _ := cli(t, cfg, "routines", "list"); !strings.Contains(out, "homelab:backup (last seen)") {
		t.Fatalf("%s", out)
	}
	if hs := cliJSON[[]engine.HookView](t, cfg, "hooks", "list"); len(hs) != 1 || hs[0].Name != "homelab:open-meet" || hs[0].On.Stream != "homelab:cal" {
		t.Fatalf("%+v", hs)
	}
	if ws := cliJSON[[]engine.StreamView](t, cfg, "streams", "list", "--remote", "homelab"); len(ws) != 1 || strings.Join(ws[0].Hooks, ",") != "homelab:open-meet" {
		t.Fatalf("%+v", ws)
	}
	running := func(c *engine.RemoteCache) {
		c.Status = &runstatus.Status{Routines: []runstatus.Routine{{Name: "backup", Running: true}}}
	}
	for state, want := range map[runstatus.RemoteState]bool{runstatus.RemoteConnected: true, runstatus.RemoteUnreachable: false} {
		keepRows(t, here, there, state, running)
		if r := cliJSON[[]engine.HookView](t, cfg, "routines", "list", "--remote", "homelab"); r[0].Running != want {
			t.Errorf("%s: running %v", state, r[0].Running)
		}
	}
	served := startServe(t, cfg, false)
	if res := served.ask(t, "routines list", map[string]any{"kind": "all"}); res.ExitCode != 0 || strings.Contains(string(res.Output), "homelab") {
		t.Fatalf("serve gave its remotes' rows: %+v", res)
	}
	if res := served.ask(t, "routines list", map[string]any{"remote": "homelab"}); res.ExitCode == 0 {
		t.Fatalf("serve listed a remote: %+v", res)
	}
}

func TestRowActions(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg, thereCfg := here.Layout.Config(), there.Layout.Config()
	enginetest.AddProgram(t, here, "raw", "executable: ./prog\nwrites: false\nsecrets:\n  - name: raw-token\n", "true\n", false)
	enginetest.AddProgram(t, there, "raw", "executable: ./prog\nwrites: false\n", "true\n", false)
	stream := hookFiles(t, streams.DescriptionFile, "executable: ./watch\nmode: poll\ninterval: 30s\n", "watch", "true\n")
	program := hookFiles(t, hooks.DescriptionFile, "executable: ./act\nwrites: false\non: {stream: keys}\n", "act", "true\n")
	cliJSON[StreamChange](t, cfg, "streams", "add", "keys", "--from", stream)
	cliJSON[HookChange](t, cfg, "hooks", "add", "press", "--from", program)
	rows := func() map[string]string {
		out := map[string]string{}
		for _, r := range cliJSON[[]engine.HookView](t, cfg, "routines", "list") {
			out[r.Name] = strings.Join(r.Actions, ",")
		}
		for _, h := range cliJSON[[]engine.HookView](t, cfg, "hooks", "list") {
			out[h.Name] = strings.Join(h.Actions, ",")
		}
		for _, w := range cliJSON[[]engine.StreamView](t, cfg, "streams", "list") {
			out["stream "+w.Name] = strings.Join(w.Actions, ",")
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
		"mine":               "run,dry-run,stop,pause,logs,report,edit,delete",
		"raw":                "run,dry-run,stop,turn-on,logs,report,sign-in,edit,delete",
		"press":              "stop,turn-on,logs,report,fire,fire-dry-run,edit,delete",
		"homelab:backup":     "run,dry-run,stop,pause,logs",
		"homelab:raw":        "run,dry-run,stop,pause,logs",
		"homelab:open-meet":  "stop,logs,fire,fire-dry-run",
		"stream keys":        "turn-on,delete",
		"stream homelab:cal": "",
	})
	if theirs := cliJSON[[]engine.HookView](t, cfg, "routines", "list", "--remote", "homelab")[0]; theirs.Health != runstatus.HealthError || theirs.Summary != "backup failed" {
		t.Fatalf("not from the remote's status: %+v", theirs)
	}
	cliJSON[RoutineChange](t, thereCfg, "routines", "pause", "raw")
	keepRows(t, here, there, runstatus.RemoteConnected, status(false))
	expect(map[string]string{"homelab:raw": "run,dry-run,stop,logs"})
	keepRows(t, here, there, runstatus.RemoteConnected, status(true))
	expect(map[string]string{"homelab:backup": "", "homelab:open-meet": ""})
}

func TestRemoteActions(t *testing.T) {
	here, there, slow := remoteCore(t)
	cfg := here.Layout.Config()
	if d := cliJSON[engine.HookView](t, cfg, "routines", "show", "homelab:backup"); d.Remote != "homelab" || d.Program == nil || d.Path != "" {
		t.Fatalf("%+v", d)
	}
	if ch := cliJSON[RoutineChange](t, cfg, "routines", "pause", "homelab:backup"); ch.Routine != "homelab:backup" || *ch.Enabled {
		t.Fatalf("%+v", ch)
	}
	if d := cliJSON[engine.HookView](t, there.Layout.Config(), "routines", "show", "backup"); d.Enabled {
		t.Fatal("not paused on the remote")
	}
	cliFails(t, cfg, "homelab:backup isn't running", "stop", "homelab:backup")
	must(t, os.WriteFile(slow, nil, 0o600))
	if started := cliJSON[RunOutput](t, cfg, "run", "homelab:backup"); started.Started == nil || started.Started.Routine != "homelab:backup" {
		t.Fatalf("%+v", started)
	}
	enginetest.WaitOutcome(t, there, "backup", runstatus.OutcomeRunning)
	if s := cliJSON[StopOutput](t, cfg, "stop", "homelab:backup"); s.Routine != "homelab:backup" || s.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("%+v", s)
	}
	must(t, os.Remove(slow))
	if s := cliJSON[StartOutput](t, cfg, "start", "homelab:backup"); s.Routine != "homelab:backup" {
		t.Fatalf("%+v", s)
	}
	enginetest.WaitOutcome(t, there, "backup", runstatus.OutcomeSuccess)

	first := cliJSON[history.RunsPage](t, cfg, "runs", "--remote", "homelab", "--limit", "1")
	if len(first.Runs) != 1 || !first.More || !strings.HasPrefix(first.Next, "homelab:backup/") {
		t.Fatalf("%+v", first)
	}
	cliFails(t, cfg, "isn't trusted, so it can't be resumed from another core", "hooks", "resume", "homelab:open-meet")
	want := "done on the remote, on homelab: `" + product.Command + " routines trust backup --yes`"
	cliFails(t, cfg, want, "routines", "trust", "homelab:backup", "--yes")
}

func TestServedRunOutlivesItsSession(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	pidFile := filepath.Join(t.TempDir(), "run.pid")
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n",
		"echo $PPID > '"+pidFile+"'\nsleep 0.5\necho 'Copied' > \"$PA_RESULT\"\n", true)
	enginetest.AddProgram(t, a, "untrusted", "executable: ./prog\nwrites: false\n", "true\n", false)
	c := startServe(t, a.Layout.Config(), false, func(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} })
	if res := c.ask(t, "start", map[string]any{"routine": "untrusted"}); res.ExitCode == 0 || !strings.Contains(res.Error, "isn't trusted") {
		t.Fatalf("started an untrusted program: %+v", res)
	}
	if res := c.ask(t, "start", map[string]any{"routine": "backup"}); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	must(t, syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL))
	enginetest.WaitOutcome(t, a, "backup", runstatus.OutcomeSuccess)
	raw := ok(os.ReadFile(pidFile))(t)
	pid := ok(strconv.Atoi(strings.TrimSpace(string(raw))))(t)
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the run didn't end")
		}
	}
}
