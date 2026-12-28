//go:build unix

package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

func remoteCore(t *testing.T) (here, there *engine.CommandsOwn, slow string) {
	t.Helper()
	there = enginetest.Fixture(t, nil, nil)
	here = enginetest.Fixture(t, nil, nil)
	thereCfg := there.Layout.Config()
	enginetest.Daemon(t, thereCfg)
	stopHere := enginetest.Daemon(t, here.Layout.Config())
	slow = filepath.Join(t.TempDir(), "slow")
	enginetest.AddProgram(t, there, "backup", "executable: ./prog\nwrites: false\n", "while [ -f '"+slow+"' ] && kill -0 "+strconv.Itoa(os.Getpid())+" 2>/dev/null; do sleep 0.1; done\necho 'Copied' > \"$PA_RESULT\"\n", true)
	enginetest.AddProgram(t, here, "mine", "executable: ./prog\nwrites: false\n", "true\n", true)
	stopHere()
	stream := routineFiles(t, streams.File, "description: My calendar\nexecutable: ./watch\nmode: poll\ninterval: 30s\n", "watch", "true\n")
	program := routineFiles(t, "routine.yaml", "description: Opens Meet\nexecutable: ./act\nwrites: true\non: {stream: cal, type: meeting.started}\n", "act", "true\n")
	for _, args := range [][]string{{"streams", "add", "cal", "--from", stream}, {"hooks", "add", "open-meet", "--from", program}} {
		mustCLI(t, thereCfg, args...)
	}
	must(t, remote.Write(here.Layout.Remotes(), "homelab", remote.Address{Destination: "me@homelab", Command: product.Command}))
	useTransport(t, []string{cliEnv + "=1"}, "--config", thereCfg, "serve")
	return here, there, slow
}

func keepRows(t *testing.T, here, there *engine.CommandsOwn, state runstatus.RemoteState, edit ...func(*engine.Followed)) {
	t.Helper()
	thereCfg := there.Layout.Config()
	rows := map[string]json.RawMessage{
		"automations": cliJSON[json.RawMessage](t, thereCfg, "automations", "list"),
		"streams":     cliJSON[json.RawMessage](t, thereCfg, "streams", "list"),
	}
	f := engine.Followed{Remote: runstatus.Remote{Name: "homelab", State: state}, Rows: rows}
	for _, e := range edit {
		e(&f)
	}
	enginetest.Follow(t, here.Layout.Config(), f)
}

func TestRemoteLists(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg := here.Layout.Config()
	swap(t, &engine.RemoteTransport, func(remote.Address, bool) serve.Transport { return silentRemote{} })
	enginetest.Daemon(t, cfg)
	routineName := func(r views.HookView) string { return r.Name }
	keepRows(t, here, there, runstatus.RemoteUnreachable)
	all := cliJSON[[]views.HookView](t, cfg, "automations", "list")
	if got := strings.Join(names(all, routineName), " "); got != "homelab:open-meet mine homelab:backup" || all[0].RemoteState != runstatus.RemoteUnreachable {
		t.Fatalf("%+v", all)
	}
	if got := all[2].Target; got.Action != "show-run" || got.Hook != "homelab:backup" || got.Remote != "homelab" {
		t.Fatalf("a remote's automation opens %+v", got)
	}
	if ps := all[0].Problems; len(ps) != 2 || !strings.HasPrefix(ps[0].Text, "homelab: ") || !strings.HasPrefix(ps[0].Fix, "on homelab: ") || ps[0].Hook != "homelab:open-meet" {
		t.Fatalf("a remote's automation's own problems: %+v", ps)
	}
	hooks := slices.DeleteFunc(slices.Clone(all), func(r views.HookView) bool { return r.On == nil })
	if got := names(cliJSON[[]views.HookView](t, cfg, "routines", "list", "--local"), routineName); strings.Join(got, " ") != "mine" {
		t.Fatalf("--local: %v", got)
	}
	cliFails(t, cfg, `no remote "nas"`, "routines", "list", "--remote", "nas")
	if out, _ := cli(t, cfg, "routines", "list"); !strings.Contains(out, "homelab:backup (last seen)") {
		t.Fatalf("%s", out)
	}
	if hs := hooks[0]; len(hooks) != 1 || hs.Name != "homelab:open-meet" || hs.On == nil || hs.On.Stream != "homelab:cal" {
		t.Fatalf("%+v", hs)
	}
	if ws := cliJSON[[]views.StreamView](t, cfg, "streams", "list", "--remote", "homelab"); len(ws) != 1 || len(ws[0].Dependents) != 1 || ws[0].Dependents[0].Name != "homelab:open-meet" {
		t.Fatalf("%+v", ws)
	}
	running := func(c *engine.Followed) {
		var rows []map[string]any
		must(t, json.Unmarshal(c.Rows["automations"], &rows))
		for _, r := range rows {
			r["running"] = r["name"] == "backup"
		}
		c.Rows["automations"] = ok(json.Marshal(rows))(t)
	}
	for state, want := range map[runstatus.RemoteState]bool{runstatus.RemoteConnected: true, runstatus.RemoteUnreachable: false} {
		keepRows(t, here, there, state, running)
		if r := cliJSON[[]views.HookView](t, cfg, "routines", "list", "--remote", "homelab"); slices.ContainsFunc(r, func(v views.HookView) bool { return v.Running }) != want {
			t.Errorf("%s: running, want %v: %+v", state, want, r)
		}
	}
	keepRows(t, here, there, runstatus.RemoteConnected, running, func(c *engine.Followed) {
		c.Status = &runstatus.Status{Nodes: []runstatus.Node{{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthError},
			ProblemsBelow: []runstatus.Reason{{Text: "backup failed", Health: runstatus.HealthError}}}}}
	})
	if s := cliJSON[runstatus.Status](t, cfg, "status", "--detail", "all"); !fromRemotes(s) {
		t.Fatalf("its remote isn't in its status: %+v", s)
	}
	served := startServe(t, cfg, false)
	rows, status := served.publishes(t)
	if strings.Contains(string(rows["automations"]), "homelab") {
		t.Fatalf("serve published its remotes' rows: %s", rows["automations"])
	}
	if fromRemotes(*status) || !status.Head().Status.Idling {
		t.Fatalf("serve published its remotes' status: %+v", status)
	}
	var graph runstatus.Status
	if res := served.ask(t, "status", map[string]any{"detail": "graph"}); res.ExitCode != 0 || json.Unmarshal(res.Output, &graph) != nil || graph.Graph == nil ||
		fromRemotes(graph) || slices.ContainsFunc(graph.Nodes, func(n runstatus.Node) bool { return strings.HasPrefix(n.Key, "remote:") }) {
		t.Fatalf("serve drew its remotes: %+v", res)
	}
}

func fromRemotes(s runstatus.Status) bool {
	return slices.ContainsFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == "remote:homelab" }) ||
		slices.ContainsFunc(s.Reaching(), func(why runstatus.Reason) bool { return why.Remote != "" })
}

func TestRowActions(t *testing.T) {
	here, there, _ := remoteCore(t)
	cfg, thereCfg := here.Layout.Config(), there.Layout.Config()
	followSilently(t)
	enginetest.Daemon(t, cfg)
	enginetest.AddProgram(t, here, "raw", "executable: ./prog\nwrites: false\nsecrets:\n  - name: raw-token\n", "true\n", false)
	enginetest.AddProgram(t, there, "raw", "executable: ./prog\nwrites: false\n", "true\n", false)
	for _, a := range []*engine.CommandsOwn{here, there} {
		if _, err := a.SetEnabled(engine.Hooks, "raw", true); err != nil {
			t.Fatal(err)
		}
	}
	stream := routineFiles(t, streams.File, "executable: ./watch\nmode: poll\ninterval: 30s\n", "watch", "true\n")
	program := routineFiles(t, "routine.yaml", "executable: ./act\nwrites: false\non: {stream: keys}\n", "act", "true\n")
	cliJSON[Change](t, cfg, "streams", "add", "keys", "--from", stream)
	cliJSON[Change](t, cfg, "hooks", "add", "press", "--from", program)
	names := func(as views.Actions) string {
		var out []string
		for _, a := range as {
			out = append(out, a.Name)
		}
		return strings.Join(out, ",")
	}
	rows := func() map[string]string {
		out := map[string]string{}
		for _, r := range cliJSON[[]views.HookView](t, cfg, "automations", "list") {
			out[r.Name] = names(r.Actions)
		}
		for _, w := range cliJSON[[]views.StreamView](t, cfg, "streams", "list") {
			out["stream "+w.Name] = names(w.Actions)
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
	status := func(readOnly bool) func(*engine.Followed) {
		return func(c *engine.Followed) {
			c.Hello = &serve.Hello{ReadOnlyKey: readOnly}
			var rows []map[string]any
			must(t, json.Unmarshal(c.Rows["automations"], &rows))
			for _, r := range rows {
				if r["name"] == "backup" {
					r["health"], r["summary"] = runstatus.HealthError, "backup failed"
				}
			}
			c.Rows["automations"] = ok(json.Marshal(rows))(t)
		}
	}
	keepRows(t, here, there, runstatus.RemoteConnected, status(false))
	expect(map[string]string{
		"mine":               "run,dry-run,review,pause,logs,report,edit,delete",
		"raw":                "review,turn-on,pause,logs,report,sign-in,edit,delete",
		"press":              "review,turn-on,logs,report,edit,delete",
		"homelab:backup":     "run,dry-run,pause,logs",
		"homelab:raw":        "pause,logs",
		"homelab:open-meet":  "logs",
		"stream keys":        "review,turn-on,pause,edit,delete",
		"stream homelab:cal": "",
	})
	if theirs := cliJSON[[]views.HookView](t, cfg, "routines", "list", "--remote", "homelab")[0]; theirs.Health != runstatus.HealthError || theirs.Summary != "backup failed" {
		t.Fatalf("not as the remote published it: %+v", theirs)
	}
	cliJSON[Change](t, thereCfg, "routines", "pause", "raw")
	keepRows(t, here, there, runstatus.RemoteConnected, status(false))
	expect(map[string]string{"homelab:raw": "logs"})
	keepRows(t, here, there, runstatus.RemoteConnected, status(true))
	expect(map[string]string{"homelab:backup": "", "homelab:open-meet": ""})
}

func TestRemoteActions(t *testing.T) {
	here, there, slow := remoteCore(t)
	cfg := here.Layout.Config()
	enginetest.Daemon(t, cfg)
	if d := cliJSON[views.HookView](t, cfg, "routines", "show", "homelab:backup"); d.Remote != "homelab" || d.Program == nil || d.Path != "" {
		t.Fatalf("%+v", d)
	}
	if ch := cliJSON[Change](t, cfg, "routines", "pause", "homelab:backup"); ch.Name != "homelab:backup" || *ch.Enabled {
		t.Fatalf("%+v", ch)
	}
	if d := cliJSON[views.HookView](t, there.Layout.Config(), "routines", "show", "backup"); d.Enabled {
		t.Fatal("not paused on the remote")
	}
	cliFails(t, cfg, "homelab:backup isn't running", "stop", "homelab:backup")
	must(t, os.WriteFile(slow, nil, 0o600))
	if started := cliJSON[StartOutput](t, cfg, "start", "homelab:backup"); started.Hook != "homelab:backup" {
		t.Fatalf("%+v", started)
	}
	enginetest.WaitOutcome(t, there, "backup", runstatus.OutcomeRunning)
	if s := cliJSON[StopOutput](t, cfg, "stop", "homelab:backup"); s.Hook != "homelab:backup" || s.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("%+v", s)
	}
	must(t, os.Remove(slow))
	if s := cliJSON[StartOutput](t, cfg, "start", "homelab:backup"); s.Hook != "homelab:backup" {
		t.Fatalf("%+v", s)
	}
	enginetest.WaitOutcome(t, there, "backup", runstatus.OutcomeSuccess)

	first := cliJSON[history.RunsPage](t, cfg, "runs", "--remote", "homelab", "--limit", "1")
	if len(first.Runs) != 1 || !first.More || !strings.HasPrefix(first.Next, "homelab:backup/") {
		t.Fatalf("%+v", first)
	}
	cliFails(t, cfg, "isn't trusted, so it can't be resumed from another core", "hooks", "resume", "homelab:open-meet")
	want := "done on the remote, on homelab: `" + product.Command + " automations trust backup --yes`"
	cliFails(t, cfg, want, "routines", "trust", "homelab:backup", "--yes")
}

func TestServedRunOutlivesItsSession(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	enginetest.Daemon(t, a.Layout.Config())
	pidFile := filepath.Join(t.TempDir(), "run.pid")
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n",
		"echo $$ > '"+pidFile+"'\nsleep 0.5\necho 'Copied' > \"$PA_RESULT\"\n", true)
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
