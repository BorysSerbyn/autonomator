//go:build unix

package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const pidStream = "echo $$ > pid.tmp && mv pid.tmp pid\nexec sleep 60\n"

func streamPID(a *App, name string) int {
	b, err := os.ReadFile(filepath.Join(a.Layout.StreamData(name), "pid"))
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid == 0 || syscall.Kill(pid, 0) != nil {
		return 0
	}
	return pid
}

func statusHook(a *App, hook string) *runstatus.Entry {
	s, err := a.Status(context.Background(), StatusQuery{})
	if err != nil {
		return nil
	}
	for i := range s.Entries {
		if s.Entries[i].Name == hook {
			return &s.Entries[i]
		}
	}
	return nil
}

func startDaemon(t *testing.T, a *App, hook string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Daemon(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	waitUntil(t, "the daemon's first pass", func() bool {
		return statusHook(a, hook) != nil
	})
	time.Sleep(300 * time.Millisecond)
}

func setEnabled(t *testing.T, a *App, hook string, on bool) time.Time {
	t.Helper()
	x, err := a.Runnable(hook)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (settings.Store{Path: a.Layout.Config(), Extra: x.Settings()}).Set(x.key("enabled"), strconv.FormatBool(on)); err != nil {
		t.Fatal(err)
	}
	if err := a.Changed(); err != nil {
		t.Fatal(err)
	}
	return time.Now()
}

func within(t *testing.T, what string, since time.Time, cond func() bool) {
	t.Helper()
	for time.Since(since) < 1500*time.Millisecond {
		if cond() {
			t.Logf("%s after %s", what, time.Since(since).Round(time.Millisecond))
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s: not within 1.5s of the change (the next pass is %s away)", what, clock.TickInterval)
}

func TestChangesTakeEffectAtOnce(t *testing.T) {
	fake := fakePermissions(t, map[string]permissions.Status{"full-disk-access": permissions.Missing})
	poll := followPoll
	followPoll = 50 * time.Millisecond
	t.Cleanup(func() { followPoll = poll })
	a := testApp(t)
	addStream(t, a, "mail", "executable: ./watch\nmode: live\npermissions: [full-disk-access]\n", pidStream)
	addOnEvents(t, a, "on-mail", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: mail}\n", "true\n")
	setEnabled(t, a, "on-mail", false)
	startDaemon(t, a, "on-mail")
	within(t, "run status says it's on", setEnabled(t, a, "on-mail", true), func() bool { h := statusHook(a, "on-mail"); return h != nil && h.Enabled })
	time.Sleep(200 * time.Millisecond)
	if streamPID(a, "mail") != 0 {
		t.Fatal("a stream runs without the permission it needs")
	}
	out, err := a.RequestPermission(context.Background(), "full-disk-access")
	if err != nil || out.Asked {
		t.Fatalf("%+v %v", out, err)
	}
	fake.set("full-disk-access", permissions.Granted)
	within(t, "the stream started", time.Now(), func() bool { return streamPID(a, "mail") != 0 })
	if report, err := a.PermissionReport(true); err != nil || report.Permissions[permissions.Index("full-disk-access")].State != permissions.Granted {
		t.Fatalf("recorded %+v %v", report, err)
	}
	pid := streamPID(a, "mail")
	at := setEnabled(t, a, "on-mail", false)
	within(t, "run status says it's off", at, func() bool { h := statusHook(a, "on-mail"); return h != nil && !h.Enabled })
	within(t, "the stream stopped", at, func() bool { return syscall.Kill(pid, 0) != nil })
}

func TestDoctorSeesASignInMadeAfterTheDaemonStarted(t *testing.T) {
	a := testApp(t)
	notDue := fmt.Sprintf("0 %d * * *", (time.Now().Hour()+12)%24)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \""+notDue+"\"\nsecrets:\n  - name: token\n", "true\n")
	startDaemon(t, a, "backup")
	if h := statusHook(a, "backup"); h == nil || h.Health != runstatus.HealthError {
		t.Fatalf("not red before signing in: %+v", h)
	}
	x, _ := a.Runnable("backup")
	if err := a.Plugins.Secrets.Set(SecretKey(x.secretPrefix(), "backup", "token"), "t"); err != nil {
		t.Fatal(err)
	}
	s, err := a.Status(context.Background(), StatusQuery{Check: true})
	if err != nil || s.Entry("backup").Health == runstatus.HealthError || slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool { return strings.Contains(r.Text, "isn't signed in") }) {
		t.Fatalf("status --check didn't check the sign-in again first: %+v %v", s, err)
	}
}

func TestAnAutomationDeletedByHandLeavesTheDaemon(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\n", "true\n")
	startDaemon(t, a, "backup")
	x, err := a.Runnable("backup")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(x.Path())); err != nil {
		t.Fatal(err)
	}
	within(t, "it left run status", time.Now(), func() bool { return statusHook(a, "backup") == nil })
}

func TestAStreamThatFailsIsRedBeforeTheNextPass(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", untilExists("fail")+"exit 1\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "true\n")
	setEnabled(t, a, "open-meet", true)
	startDaemon(t, a, "open-meet")
	failing := func() bool {
		s, err := a.Status(context.Background(), StatusQuery{})
		return err == nil && slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool { return strings.HasPrefix(r.Text, "the stream cal is failing") })
	}
	if failing() {
		t.Fatal("failing before it failed")
	}
	if err := os.WriteFile(filepath.Join(a.Layout.StreamData("cal"), "fail"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	failed := time.Now()
	waitUntil(t, "the stream's failure", failing)
	if took := time.Since(failed); took > clock.TickInterval/3 {
		t.Fatalf("shown %s after it failed, as late as a pass", took)
	}
}

func TestAClockThatCantTickIsTheDaemonsError(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "backup", "autonomator.schedule: \"0 * * * *\"\n")
	if err := os.WriteFile(a.Layout.SchedulerState(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	startDaemon(t, a, "backup")
	cant := func() bool {
		s, err := a.Status(context.Background(), StatusQuery{})
		return err == nil && slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool { return strings.HasPrefix(r.Text, "the daemon can't work: ") })
	}
	if !cant() {
		t.Fatal("not red while the clock can't tick")
	}
	if err := os.Remove(a.Layout.SchedulerState()); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	waitUntil(t, "the clock ticking again", func() bool { return !cant() })
}
