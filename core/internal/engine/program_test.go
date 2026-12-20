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

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func run(t *testing.T, a *engine.App, name string, o engine.RunOptions) (*engine.RunResult, error) {
	t.Helper()
	x, err := a.InstalledAutomation(name)
	if err != nil {
		t.Fatal(err)
	}
	return a.Run(context.Background(), x.Name(), o)
}

func latest(t *testing.T, a *engine.App, name string) *history.Entry {
	t.Helper()
	runs, err := history.List(a.Layout.History(), history.Filter{Hook: name, Limit: 1})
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
	a := enginetest.Fixture(t, nil, nil)
	enginetest.Daemon(t, a.Layout.Config())
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	enginetest.AddProgram(t, a, "loop", "executable: ./prog\nwrites: false\n",
		"sh -c 'trap \"\" TERM; while :; do sleep 1; done' &\necho $! > "+pidFile+"\nwait\n", true)
	done := enginetest.RunByDaemon(a, "loop")
	enginetest.WaitOutcome(t, a, "loop", runstatus.OutcomeRunning)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(pidFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("it never started its child")
		}
	}
	if _, err := a.Stop(context.Background(), "loop"); err != nil {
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
	a := enginetest.Fixture(t, nil, nil)
	p := enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n", "echo hi\n", false)
	for _, dry := range []bool{false, true} {
		if _, err := run(t, a, "backup", engine.RunOptions{DryRun: dry}); err == nil || !strings.Contains(err.Error(), "not trusted yet") {
			t.Fatalf("an untrusted program ran (dry run %v): %v", dry, err)
		}
	}
	x, _ := a.InstalledAutomation("backup")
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
	if err != nil || !strings.Contains(why.String(), "has another executable") {
		t.Fatalf("%q %v", why, err)
	}
	if _, err := run(t, a, "backup", engine.RunOptions{}); err == nil {
		t.Fatal("a changed executable ran")
	}
	enginetest.AddProgram(t, a, "other", "executable: ./prog\nwrites: false\n", "true\n", true)
	src := filepath.Join(t.TempDir(), "routine.yaml")
	_ = os.WriteFile(filepath.Join(filepath.Dir(src), "prog"), []byte("#!/bin/sh\ntrue\n"), 0o755)
	_ = os.WriteFile(src, []byte("executable: ./prog\nwrites: true\n"), 0o600)
	d, err := automations.Parse("other", src, "executable: ./prog\nwrites: true\n")
	staged := ""
	if err == nil {
		staged, err = automations.Stage(a.Layout.Automations(), d)
	}
	if err == nil {
		err = automations.Write(a.Layout.Automations(), d, staged)
	}
	if err != nil {
		t.Fatal(err)
	}
	a.Reread()
	a.LoadInstallations()
	y, _ := a.InstalledAutomation("other")
	if why, _ := a.Untrusted(y); !strings.Contains(why.String(), "now writes") || strings.Contains(why.String(), "description file") {
		t.Fatalf("%q", why)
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
	a := enginetest.Fixture(t, nil, nil)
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
	if f, _ := a.Notifications(); len(f.Notifications) != 0 {
		t.Fatal("a dry run notified")
	}
	if res, err = run(t, a, "backup", engine.RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if res.Program == nil || res.Program.ExitCode != 0 || res.Agent != nil {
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
	f, _ := a.Notifications()
	if first := f.Notifications[0]; len(f.Notifications) != 20 || first.Source != notifications.SourceRun || first.URL != "https://github.com/acme/app/pull/7" ||
		first.Hook != "backup" || first.Run == "" || !f.Notifications[1].Waiting() {
		t.Fatalf("%+v", f.Notifications[:2])
	}
	if e := latest(t, a, "backup"); e.Program == nil || e.Program.Summary != "Copied 3 files" || e.Program.Checksum == "" || len(e.Program.NotifyProblems) != 4 {
		t.Fatalf("history: %+v", e.Program)
	}
	if f, _ := a.Notifications(); len(f.Waiting()) != 1 {
		t.Fatalf("waiting: %+v", f.Waiting())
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
	enginetest.AddProgram(t, a, "unsigned", "executable: ./prog\nwrites: false\nsecrets:\n  - name: api-token\n", succeeds, true)
	if _, err := run(t, a, "unsigned", engine.RunOptions{}); err == nil || !strings.Contains(err.Error(), "auth login unsigned") {
		t.Fatalf("%v", err)
	}
	if r := enginetest.LastRun(a, "unsigned"); r.Outcome != runstatus.OutcomeNeedsReauth {
		t.Fatalf("%+v", r)
	}
	clocked := engine.RunOptions{DryRun: true, Occurrence: occurrence.At("backup", occurrence.OnEvent, time.Now())}
	if res, err := run(t, a, "backup", clocked); err != nil || !strings.Contains(res.Program.Output, "trigger schedule") {
		t.Fatalf("on the clock: %+v %v", res, err)
	}
}

func TestAFailedRunRecordsItsReasonInWords(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	enginetest.AddProgram(t, a, "sync", "executable: ./prog\nwrites: false\nneeds: [nosuchapp]\n", "true\n", true)
	if _, err := run(t, a, "sync", engine.RunOptions{}); err == nil {
		t.Fatal("ran without the app it needs")
	}
	if r := enginetest.LastRun(a, "sync"); r == nil || r.Reason == "" || strings.Contains(r.Reason, "{") {
		t.Fatalf("recorded reason: %+v", r)
	}
	if e := latest(t, a, "sync"); strings.Contains(e.Reason, "{") {
		t.Fatalf("history: %q", e.Reason)
	}
}

func TestARunWhoseHistoryCantBeSavedRunsAndTheDataFolderSaysSoUntilItCan(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	d := enginetest.Load(t, a.Layout.Config())
	enginetest.RunDaemon(t, d)
	enginetest.AddProgram(t, a, "p", "executable: ./prog\nwrites: false\n", "true\n", true)
	history := filepath.Join(a.Layout.History(), "p")
	if err := os.MkdirAll(history, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(history, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(history, 0o700) })
	unsaved := func() bool {
		s, err := a.Status(context.Background(), engine.StatusQuery{})
		if err != nil {
			t.Fatal(err)
		}
		for _, why := range s.Reasons {
			if strings.HasPrefix(why.Text, "the run history of p can't be saved: ") {
				return true
			}
		}
		return false
	}
	if err := <-enginetest.RunByDaemon(a, "p"); err != nil {
		t.Fatalf("a run whose history can't be saved failed: %v", err)
	}
	if !unsaved() {
		t.Fatal("the status doesn't say the run's history can't be saved")
	}
	if err := d.Changed(); err != nil {
		t.Fatal(err)
	}
	if !unsaved() {
		t.Fatal("the app's own runs cleared it")
	}
	if err := os.Chmod(history, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := <-enginetest.RunByDaemon(a, "p"); err != nil {
		t.Fatal(err)
	}
	if unsaved() {
		t.Fatal("the history saved again, but the status still says it can't be")
	}
}
