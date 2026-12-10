//go:build unix

package engine_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func run(t *testing.T, a *engine.App, name string, o engine.RunOptions) (*engine.RunResult, error) {
	t.Helper()
	x, err := a.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	return a.Run(context.Background(), x, o)
}

func latest(t *testing.T, a *engine.App, name string) *history.Entry {
	t.Helper()
	runs, err := history.List(a.Layout.History(), history.Filter{Routine: name, Limit: 1})
	if err != nil || len(runs) == 0 {
		t.Fatalf("no runs of %s: %v", name, err)
	}
	e, err := history.Get(a.Layout.History(), runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestProgramStopKillsTheGroup(t *testing.T) {
	engine.FastPolls(t)
	a, _ := enginetest.Fixture(t, nil, nil)
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	enginetest.AddProgram(t, a, "loop", "executable: ./prog\nwrites: false\n",
		"sh -c 'trap \"\" TERM; while :; do sleep 1; done' &\necho $! > "+pidFile+"\nwait\n", true)
	done := enginetest.RunNamed(t, a, "loop", engine.RunOptions{})
	enginetest.WaitOutcome(t, a, "loop", runstatus.OutcomeRunning)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(pidFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("it never started its child")
		}
	}
	if err := a.RequestStop("loop", false); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, engine.ErrStopped) {
			t.Fatalf("run returned %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the run didn't stop")
	}
	if r := enginetest.LastRun(a, "loop"); r.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("%+v", r)
	}
	b, _ := os.ReadFile(pidFile)
	var pid int
	_, _ = fmt.Sscan(strings.TrimSpace(string(b)), &pid)
	for deadline := time.Now().Add(2 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("its child outlived the stop")
		}
	}
}

func TestProgramTrust(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	p := enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n", "echo hi\n", false)
	for _, dry := range []bool{false, true} {
		if _, err := run(t, a, "backup", engine.RunOptions{DryRun: dry}); err == nil || !strings.Contains(err.Error(), "not trusted yet") {
			t.Fatalf("an untrusted program ran (dry run %v): %v", dry, err)
		}
	}
	x, _ := a.Find("backup")
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, a, "backup", engine.RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Executable, []byte("#!/bin/sh\necho swapped\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	why, err := a.Untrusted(x)
	if err != nil || !strings.Contains(why, "has another executable") {
		t.Fatalf("%q %v", why, err)
	}
	if _, err := run(t, a, "backup", engine.RunOptions{}); err == nil {
		t.Fatal("a changed executable ran")
	}
	enginetest.AddProgram(t, a, "other", "executable: ./prog\nwrites: false\n", "true\n", true)
	src := filepath.Join(t.TempDir(), programs.DescriptionFile)
	_ = os.WriteFile(filepath.Join(filepath.Dir(src), "prog"), []byte("#!/bin/sh\ntrue\n"), 0o755)
	_ = os.WriteFile(src, []byte("executable: ./prog\nwrites: true\npermissions: [screen-recording]\n"), 0o600)
	if _, err := programs.In(a.Layout.Programs()).Add("other", src, true); err != nil {
		t.Fatal(err)
	}
	y, _ := a.Find("other")
	if why, _ := a.Untrusted(y); !strings.Contains(why, "now writes") || !strings.Contains(why, "needs the screen-recording permission now") || strings.Contains(why, "description file") {
		t.Fatalf("%q", why)
	}
}

func TestProgramDryRun(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	enginetest.AddProgram(t, a, "writer", "executable: ./prog\nargs: [--all]\nwrites: true\n", "echo \"args: $*\"\n", true)
	enginetest.AddProgram(t, a, "reader", "executable: ./prog\nargs: [--all]\nwrites: false\n", "echo \"args: $*\"\n", true)
	for name, want := range map[string]string{"writer": "args: --all --dry-run", "reader": "args: --all"} {
		res, err := run(t, a, name, engine.RunOptions{DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(res.Program.Output); got != want || !res.Program.DryRun {
			t.Fatalf("%s: %q", name, got)
		}
		if runs, _ := history.List(a.Layout.History(), history.Filter{Routine: name}); len(runs) != 0 {
			t.Fatalf("%s: a dry run left a record", name)
		}
	}
}

const succeeds = `echo "args: $*"
echo "in $(pwd), trigger $PA_TRIGGER, home $HOME, token $API_TOKEN"
echo "Copied 3 files" > "$PA_RESULT"
echo '{"title":"Review requested","body":"acme/app#7","url":"https://github.com/acme/app/pull/7"}' >> "$PA_NOTIFY"
echo '{"title":"Fix the build","body":"main is red","acknowledge":true}' >> "$PA_NOTIFY"
echo '{"title":"bad link","url":"file:///etc/passwd"}' >> "$PA_NOTIFY"
echo 'not json' >> "$PA_NOTIFY"
echo '{"title":"to ack, no body","acknowledge":true}' >> "$PA_NOTIFY"
i=0; while [ $i -lt 20 ]; do echo '{"title":"more"}' >> "$PA_NOTIFY"; i=$((i+1)); done
`

func TestAProgramsRun(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	key := engine.SecretKey("program", "backup", "api-token")
	if err := enginetest.Secrets.Set(key, "s3cret"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = enginetest.Secrets.Delete(key) })
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nargs: [--quiet]\nwrites: false\nsecrets:\n  - name: api-token\n", succeeds, true)
	enginetest.AddProgram(t, a, "fails", "executable: ./prog\nwrites: false\n", "echo 'disk full' >&2\nexit 2\n", true)
	enginetest.AddProgram(t, a, "slow", "executable: ./prog\nwrites: false\ntimeout: 100ms\n", "sleep 30\n", true)

	res, err := run(t, a, "backup", engine.RunOptions{DryRun: true})
	if err != nil || len(res.Program.Notified) != 20 || res.Program.Notified[0] != "would notify: Review requested" {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if f, _ := notifications.Load(a.Layout.Notifications()); len(f.Notifications) != 0 {
		t.Fatal("a dry run notified")
	}
	if res, err = run(t, a, "backup", engine.RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if res.Kind != engine.KindProgram || res.Program == nil || res.Program.ExitCode != 0 || res.Agent != nil {
		t.Fatalf("%+v", res)
	}
	out := res.Program.Output
	if !strings.Contains(out, "args: --quiet\n") || !strings.Contains(out, filepath.Join("program-data", "backup")+", trigger") ||
		!strings.Contains(out, "trigger manual") || !strings.Contains(out, "token s3cret") {
		t.Fatalf("output: %s", out)
	}
	if run := enginetest.LastRun(a, "backup"); run.Outcome != runstatus.OutcomeSuccess || run.Reason != "Copied 3 files" {
		t.Fatalf("run status: %+v", run)
	}
	p := res.Program
	if len(p.Notified) != 20 || len(p.NotifyProblems) != 4 || !strings.Contains(p.NotifyProblems[3], "2 more notifications dropped") ||
		!strings.Contains(p.NotifyProblems[0], "line 3") || !strings.Contains(p.NotifyProblems[2], "body is required") {
		t.Fatalf("notified %v, problems %v", p.Notified, p.NotifyProblems)
	}
	f, _ := notifications.Load(a.Layout.Notifications())
	if first := f.Notifications[0]; len(f.Notifications) != 20 || first.Kind != notifications.KindRun || first.URL != "https://github.com/acme/app/pull/7" ||
		first.Routine != "backup" || first.Run == "" || first.Hook || !f.Notifications[1].Waiting() {
		t.Fatalf("%+v", f.Notifications[:2])
	}
	if e := latest(t, a, "backup"); e.Kind != "program" || e.Program.Summary != "Copied 3 files" || e.Program.Checksum == "" || len(e.Program.NotifyProblems) != 4 {
		t.Fatalf("history: %+v", e.Program)
	}
	if s, _ := runstatus.Load(a.Layout.RunStatus()); s.PendingAcknowledgements != 1 {
		t.Fatalf("waiting: %+v", s.Waiting)
	}

	if _, err := run(t, a, "fails", engine.RunOptions{}); err == nil {
		t.Fatal("a program that exited 2 succeeded")
	}
	if r := enginetest.LastRun(a, "fails"); r.Outcome != runstatus.OutcomeFailed || !strings.Contains(r.Reason, "status 2: disk full") {
		t.Fatalf("%+v", r)
	}
	if _, err := run(t, a, "slow", engine.RunOptions{}); err == nil || !strings.Contains(err.Error(), "timed out after 100ms (routines.slow.timeout)") {
		t.Fatalf("%v", err)
	}
}
