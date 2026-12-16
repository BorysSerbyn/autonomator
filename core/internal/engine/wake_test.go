//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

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
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil || s == nil {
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
	if err := a.Changed(time.Now()); err != nil {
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
	t.Fatalf("%s: not within 1.5s of the change (the next pass is %s away)", what, TickInterval)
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
	out, err := a.RequestPermission(context.Background(), "full-disk-access", time.Now())
	if err != nil || out.Asked {
		t.Fatalf("%+v %v", out, err)
	}
	fake.set("full-disk-access", permissions.Granted)
	within(t, "the stream started", time.Now(), func() bool { return streamPID(a, "mail") != 0 })
	if got := a.PermissionState().Of("full-disk-access"); got != permissions.Granted {
		t.Fatalf("recorded %s", got)
	}
	pid := streamPID(a, "mail")
	at := setEnabled(t, a, "on-mail", false)
	within(t, "run status says it's off", at, func() bool { h := statusHook(a, "on-mail"); return h != nil && !h.Enabled })
	within(t, "the stream stopped", at, func() bool { return syscall.Kill(pid, 0) != nil })
	within(t, "the wake file was taken", at, func() bool { _, err := os.Stat(a.Layout.WakeRequest()); return os.IsNotExist(err) })
}

func TestTheSchedulerSeesASignInMadeAfterItStarted(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\nsecrets:\n  - name: token\n", "true\n")
	startDaemon(t, a, "backup")
	if h := statusHook(a, "backup"); h == nil || h.Health != runstatus.HealthError {
		t.Fatalf("not red before signing in: %+v", h)
	}
	x, _ := a.Runnable("backup")
	if err := a.Plugins.Secrets.Set(SecretKey(x.secretPrefix(), "backup", "token"), "t"); err != nil {
		t.Fatal(err)
	}
	if err := a.Wake(); err != nil {
		t.Fatal(err)
	}
	within(t, "the status saw the sign-in", time.Now(), func() bool { h := statusHook(a, "backup"); return h != nil && h.Health != runstatus.HealthError })
}
