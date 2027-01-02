//go:build unix

package engine_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func run(t *testing.T, a *engine.CommandsOwn, q engine.RunAsked) (*engine.RunResult, error) {
	t.Helper()
	return a.RunByDaemon(context.Background(), q, io.Discard)
}

func latest(t *testing.T, a *engine.CommandsOwn, name string) *history.Entry {
	t.Helper()
	runs, err := history.List(a.Layout.History(), history.Filter{Hook: name, Limit: 1})
	if err != nil || len(runs) == 0 {
		t.Fatalf("no runs of %s: %v", name, err)
	}
	e, err := a.RunEntry(runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestProgramStopKillsTheGroup(t *testing.T) {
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
	if _, err := a.Stop(context.Background(), "loop", false); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), engine.ErrStopped.Error()) {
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
	enginetest.Daemon(t, a.Layout.Config())
	p := enginetest.AddProgram(t, a, "backup", "executable: ./prog\nwrites: false\n", "echo hi\n", false)
	for _, dry := range []bool{false, true} {
		if _, err := run(t, a, engine.RunAsked{Name: "backup", DryRun: dry}); err == nil || !strings.Contains(err.Error(), "not trusted yet") {
			t.Fatalf("an untrusted program ran (dry run %v): %v", dry, err)
		}
	}
	x, _ := a.InstalledAutomation("backup")
	if err := a.TrustNow(x.Name()); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, a, engine.RunAsked{Name: "backup"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Executable, []byte("#!/bin/sh\necho swapped\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	enginetest.FilesChanged(t, a)
	why, err := a.Untrusted(x.Store(), x.Name())
	if err != nil || !strings.Contains(why.String(), "has another executable") {
		t.Fatalf("%q %v", why, err)
	}
	if _, err := run(t, a, engine.RunAsked{Name: "backup"}); err == nil {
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
	enginetest.FilesChanged(t, a)
	y, _ := a.InstalledAutomation("other")
	if why, _ := a.Untrusted(y.Store(), y.Name()); !strings.Contains(why.String(), "now writes") || strings.Contains(why.String(), "description file") {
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
	enginetest.Daemon(t, a.Layout.Config())
	key := engine.SecretKey("program", "backup", "api-token")
	if err := enginetest.Secrets.Set(key, "s3cret"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = enginetest.Secrets.Delete(key) })
	enginetest.AddProgram(t, a, "backup", "executable: ./prog\nargs: [--quiet]\nwrites: false\nsecrets:\n  - name: api-token\n", succeeds, true)
	enginetest.AddProgram(t, a, "fails", "executable: ./prog\nwrites: false\n", "echo 'disk full' >&2\nexit 2\n", true)
	enginetest.AddProgram(t, a, "slow", "executable: ./prog\nwrites: false\ntimeout: 100ms\n", "sleep 30\n", true)

	res, err := run(t, a, engine.RunAsked{Name: "backup", DryRun: true})
	if err != nil || len(res.Program.Notified) != 20 || res.Program.Notified[0] != "would notify: Review requested" {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if f, _ := a.Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}); len(f.Notifications) != 0 {
		t.Fatal("a dry run notified")
	}
	if res, err = run(t, a, engine.RunAsked{Name: "backup"}); err != nil {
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
	f, _ := a.Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
	if first := f.Notifications[0]; len(f.Notifications) != 20 || first.Source != notifications.SourceRun || first.URL != "https://github.com/acme/app/pull/7" ||
		first.Hook != "backup" || first.Run == "" || !f.Notifications[1].Waiting {
		t.Fatalf("%+v", f.Notifications[:2])
	}
	if e := latest(t, a, "backup"); e.Program == nil || e.Program.Summary != "Copied 3 files" || e.Program.Checksum == "" || len(e.Program.NotifyProblems) != 4 {
		t.Fatalf("history: %+v", e.Program)
	}
	if f, _ := a.Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}}); len(f.Waiting()) != 1 {
		t.Fatalf("waiting: %+v", f.Waiting())
	}

	if _, err := run(t, a, engine.RunAsked{Name: "fails"}); err == nil {
		t.Fatal("a program that exited 2 succeeded")
	}
	if r := enginetest.LastRun(a, "fails"); r.Outcome != runstatus.OutcomeFailed || !strings.Contains(r.Reason, "status 2: disk full") {
		t.Fatalf("%+v", r)
	}
	if _, err := run(t, a, engine.RunAsked{Name: "slow"}); err == nil || !strings.Contains(err.Error(), "timed out after 100ms (automations.slow.timeout)") {
		t.Fatalf("%v", err)
	}
	addSignedOutMeanwhile(t, a, "unsigned")
	if _, err := run(t, a, engine.RunAsked{Name: "unsigned"}); err == nil || !strings.Contains(err.Error(), "auth login unsigned") {
		t.Fatalf("%v", err)
	}
	if r := enginetest.LastRun(a, "unsigned"); r.Outcome != runstatus.OutcomeNeedsReauth {
		t.Fatalf("%+v", r)
	}
}

func addSignedOutMeanwhile(t *testing.T, a *engine.CommandsOwn, name string) {
	t.Helper()
	key := engine.SecretKey("program", name, "api-token")
	if err := enginetest.Secrets.Set(key, "k"); err != nil {
		t.Fatal(err)
	}
	enginetest.AddProgram(t, a, name, "executable: ./prog\nwrites: false\nsecrets:\n  - name: api-token\n", succeeds, true)
	if err := enginetest.Secrets.Delete(key); err != nil {
		t.Fatal(err)
	}
}

func TestAFailedRunRecordsItsReasonInWords(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	enginetest.Daemon(t, a.Layout.Config())
	addSignedOutMeanwhile(t, a, "sync")
	if _, err := run(t, a, engine.RunAsked{Name: "sync"}); err == nil {
		t.Fatal("ran without the secret it needs")
	}
	if r := enginetest.LastRun(a, "sync"); r == nil || r.Reason == "" || strings.Contains(r.Reason, "{") {
		t.Fatalf("recorded reason: %+v", r)
	}
	if e := latest(t, a, "sync"); strings.Contains(e.Reason, "{") {
		t.Fatalf("history: %q", e.Reason)
	}
}

func TestNothingRunsWhileItsHistoryCantBeSavedAndTheStatusSaysSoUntilItCan(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	enginetest.Daemon(t, a.Layout.Config())
	enginetest.AddProgram(t, a, "p", "executable: ./prog\nwrites: false\n", "true\n", true)
	history := filepath.Join(a.Layout.History(), "p")
	if err := os.MkdirAll(history, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(history, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(history, 0o700) })
	among := func(detail runstatus.Detail) bool {
		s, err := a.Status(context.Background(), engine.StatusQuery{Detail: detail})
		if err != nil {
			t.Fatal(err)
		}
		listed := slices.ContainsFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == "history:p" })
		if below := slices.ContainsFunc(s.Nodes, func(n runstatus.Node) bool { return slices.Contains(n.Below, "history:p") }); below != listed {
			t.Errorf("with detail %s, the history is listed: %v, and below its automation: %v", detail, listed, below)
		}
		return listed
	}
	unsaved := func() bool {
		if !among(runstatus.DetailLoops) {
			t.Error("the control loops don't show the history")
		}
		s, err := a.Status(context.Background(), engine.StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Fatal(err)
		}
		for _, why := range s.Reaching() {
			if strings.HasPrefix(why.Text, "the run history of p can't be saved: ") {
				return among(runstatus.DetailAll) && among(runstatus.DetailGraph)
			}
		}
		if among(runstatus.DetailAll) || among(runstatus.DetailGraph) {
			t.Error("a history with nothing wrong is sent to an open app")
		}
		return false
	}
	if err := <-enginetest.RunByDaemon(a, "p"); err == nil || !strings.Contains(err.Error(), "its run history can't be saved") {
		t.Fatalf("run while its history can't be saved: %v", err)
	}
	if !unsaved() {
		t.Fatal("the status doesn't say the run's history can't be saved")
	}
	enginetest.FilesChanged(t, a)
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
