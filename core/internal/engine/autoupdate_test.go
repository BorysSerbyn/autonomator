package engine

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestUpdatesInstallThemselves(t *testing.T) {
	a := testApp(t)
	t.Setenv("INVOCATION_ID", "")
	origBlocked, origCmd, origVersion := autoBlocked, updateCommand, product.Version
	t.Cleanup(func() { autoBlocked, updateCommand, product.Version = origBlocked, origCmd, origVersion })
	product.Version = "1.0.0"
	blocked := ""
	autoBlocked = func() string { return blocked }
	var started [][]string
	startErr := error(nil)
	updateCommand = func(_ *App, env []string) (*exec.Cmd, error) {
		started = append(started, env)
		if startErr != nil {
			return nil, startErr
		}
		return exec.Command(os.Args[0], "-test.run=^$"), nil
	}
	now := time.Now()
	if err := a.change(&releaseRead{update.Reading{At: now, Latest: "v2.0.0", Downloadable: true}}); err != nil {
		t.Fatal(err)
	}
	var failed error
	install := func() {
		t.Helper()
		readUpdateNow(t, a)
		n := a.graph.appUpdate()
		was := n.start.made.Load()
		if err := sensedNow(a, decideUpdate); err != nil {
			t.Fatal(err)
		}
		if n.start.made.Load() != was {
			failed = n.install(a, dispatch.Due{})
		}
	}
	waiting := func() string {
		t.Helper()
		return ok(a.UpdateStatus())(t).Waiting
	}

	running := runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeRunning}
	writeUntrusted(t, a, "standup", "")
	recordRan(t, a, "standup", running)
	install()
	if len(started) != 0 || !strings.Contains(waiting(), "standup is running") {
		t.Fatalf("while running: started %v, waiting %q", started, waiting())
	}
	finished := now
	running.Outcome, running.FinishedAt = runstatus.OutcomeSuccess, &finished
	recordRan(t, a, "standup", running)

	blocked = "a development build"
	install()
	if len(started) != 0 {
		t.Fatalf("blocked: started %v", started)
	}
	blocked = ""

	startErr = errors.New("no executable")
	long := now.Add(-25 * time.Hour)
	if err := atomicfile.WriteJSON(a.Layout.UpdateProgress(), update.Progress{Tag: "v2.0.0", StartedAt: long, UpdatedAt: long, FinishedAt: &long, Error: "it failed"}); err != nil {
		t.Fatal(err)
	}
	install()
	if list := ok(a.Notifications())(t).Notifications; len(started) != 1 || failed == nil || len(list) != 0 {
		t.Fatalf("a day after it failed, it couldn't start: started %v, failed %v, told %+v", started, failed, list)
	}
	install()
	if len(started) != 1 || !strings.Contains(waiting(), "didn't finish") {
		t.Fatalf("after it couldn't start: started %v, waiting %q", started, waiting())
	}

	startErr = nil
	if err := a.change(&releaseRead{update.Reading{At: now, Latest: "v2.1.0", Downloadable: true}}); err != nil {
		t.Fatal(err)
	}
	install()
	install()
	if len(started) != 2 || !strings.Contains(strings.Join(started[1], " "), AutoUpdateEnv+"=1") {
		t.Fatalf("a newer release: started %v", started)
	}

	for i, at := range []time.Time{time.Now().Add(-startLapses), time.Now().Add(time.Hour)} {
		if err := os.Remove(a.Layout.UpdateProgress()); err != nil {
			t.Fatal(err)
		}
		if err := a.change(&updateStarting{At: at}); err != nil {
			t.Fatal(err)
		}
		install()
		if len(started) != 3+i {
			t.Fatalf("a start at %s whose progress never came: started %v", at, started)
		}
	}
}

func TestAnUpdateThatFailedOrDiedNeedsAttention(t *testing.T) {
	a := testApp(t)
	origVersion := product.Version
	t.Cleanup(func() { product.Version = origVersion })
	product.Version = "1.0.0"
	tried := func(p update.Progress) *runstatus.Reason {
		t.Helper()
		if err := atomicfile.WriteJSON(a.Layout.UpdateProgress(), p); err != nil {
			t.Fatal(err)
		}
		readUpdateNow(t, a)
		for _, r := range judgedStatus(t, a, time.Now()).Reaching() {
			if r.Health == runstatus.HealthAttention && r.Action == "show-updates" {
				return &r
			}
		}
		return nil
	}
	now := time.Now()
	if r := tried(update.Progress{Tag: "v2.0.0", StartedAt: now, UpdatedAt: now, FinishedAt: &now, Error: "the signature doesn't match"}); r == nil || !strings.Contains(r.Text, "the signature doesn't match") {
		t.Fatalf("a failed update: %+v", r)
	}
	if r := tried(update.Progress{Tag: "v2.0.0", StartedAt: now, UpdatedAt: now}); r != nil {
		t.Fatalf("an update installing: %+v", r)
	}
	quiet := now.Add(-time.Hour)
	unlock, err := filelock.Lock(a.Layout.UpdateLock(), true)
	if err != nil {
		t.Fatal(err)
	}
	if r := tried(update.Progress{Tag: "v2.0.0", StartedAt: quiet, UpdatedAt: quiet}); r != nil {
		t.Fatalf("a quiet update still installing: %+v", r)
	}
	unlock()
	if r := tried(update.Progress{Tag: "v2.0.0", StartedAt: quiet, UpdatedAt: quiet}); r == nil || !strings.Contains(r.Text, "stopped before it finished") {
		t.Fatalf("an update that died: %+v", r)
	}
	if r := tried(update.Progress{Tag: "v2.0.0", StartedAt: now, UpdatedAt: now, FinishedAt: &now, Step: "Updated"}); r != nil {
		t.Fatalf("an update that worked: %+v", r)
	}
	product.Version = "2.0.0"
	if r := tried(update.Progress{Tag: "v2.0.0", StartedAt: now, UpdatedAt: now, FinishedAt: &now, Error: "it failed"}); r != nil {
		t.Fatalf("a failed update to what's installed since: %+v", r)
	}
}

func readUpdateNow(t *testing.T, a *App) {
	t.Helper()
	if err := sensedNow(a, readUpdate); err != nil {
		t.Fatal(err)
	}
}

func TestRunning(t *testing.T) {
	now := time.Now()
	old := now.Add(-time.Hour)
	s := &RunFacts{Hooks: map[string]runstatus.Ran{
		"a": {LastRun: &runstatus.Run{StartedAt: old, Deadline: &old, Outcome: runstatus.OutcomeRunning}},
		"b": {LastRun: &runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeQueued}},
	}}
	if busy := running(s, now); busy != "" {
		t.Fatalf("stuck or queued: %q", busy)
	}
	s.Hooks = map[string]runstatus.Ran{"h": {LastRun: &runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeRunning}}}
	if busy := running(s, now); busy != "h is running" {
		t.Fatalf("a hook running: %q", busy)
	}
}

func TestAnUpdateThatFinishedInTheBackgroundIsInTheStatusUntilTheDaemonStops(t *testing.T) {
	a := testApp(t)
	finished := time.Now().Add(-time.Hour).Truncate(time.Second)
	updated := func(b *App, p update.Progress) *runstatus.Updated {
		t.Helper()
		if err := atomicfile.WriteJSON(b.Layout.UpdateProgress(), p); err != nil {
			t.Fatal(err)
		}
		readUpdateNow(t, b)
		return judgedStatus(t, b, time.Now()).Updated
	}
	if u := updated(a, update.Progress{Tag: "v2.0.0", StartedAt: finished, FinishedAt: &finished}); u != nil {
		t.Fatalf("one installed in a terminal: %+v", u)
	}
	later := finished.Add(time.Minute)
	background := update.Progress{Tag: "v2.1.0", StartedAt: later, FinishedAt: &later, Detached: true, Automatic: true}
	if u := updated(a, background); u == nil || !u.At.Equal(later) || *u != (runstatus.Updated{Tag: "v2.1.0", At: u.At, Automatic: true, Text: product.Name + " updated to 2.1.0"}) {
		t.Fatalf("one installed in the background: %+v", u)
	}
	restarted(a)
	if u := updated(a, background); u == nil {
		t.Fatal("one the daemon stopped before it told me of")
	}
	for _, n := range reporters.Updated(nil, judgedStatus(t, a, time.Now())) {
		if err := a.graph.loop.submit(&reporting, Changes{Notifications: []Notification{{Notice: reporters.Notice{Notification: n}}}}); err != nil {
			t.Fatal(err)
		}
	}
	restarted(a)
	if u := updated(a, background); u != nil {
		t.Fatalf("the same update, after the daemon started again: %+v", u)
	}
	longAgo := time.Now().Add(-a.notificationRetention() - time.Hour)
	if u := updated(a, update.Progress{Tag: "v2.0.5", StartedAt: longAgo, FinishedAt: &longAgo, Detached: true}); u != nil {
		t.Fatalf("one whose notification may be gone: %+v", u)
	}
	failed := update.Progress{Tag: "v2.2.0", StartedAt: later, FinishedAt: &later, Detached: true, Error: "no disk"}
	if u := updated(a, failed); u != nil {
		t.Fatalf("one that failed: %+v", u)
	}
}
