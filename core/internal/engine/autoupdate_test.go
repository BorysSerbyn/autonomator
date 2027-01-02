package engine

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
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
	updateCommand = func(_ Layout, env []string) (*exec.Cmd, error) {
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
	install := func() {
		t.Helper()
		readUpdateNow(t, a)
		if err := decidedNow(a, a.graph.appUpdate(), a.graph.appUpdate().decideUpdate); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := ranNamed(a, "install updates"); err != nil {
				t.Fatal(err)
			}
		}
	}
	waiting := func() string {
		t.Helper()
		return ok(asked(a).UpdateStatus())(t).Waiting
	}

	running := runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeRunning}
	writeUntrusted(t, a, "standup", "")
	goes := nowGoes(t, a, "standup", running)
	install()
	if len(started) != 0 || !strings.Contains(waiting(), "standup is running") {
		t.Fatalf("while running: started %v, waiting %q", started, waiting())
	}
	finished := now
	running.ID = lastRunOf(a, "standup").ID
	if err := goes.ends(); err != nil {
		t.Fatal(err)
	}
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
	if len(started) != 1 {
		t.Fatalf("a day after it failed: started %v", started)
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
	if err := errors.Join(sensedNow(a, a.graph.appUpdate(), a.graph.appUpdate().readUpdate), decidedNow(a, a.graph.notifyTool(), a.graph.notifyTool().fileUpdateNotice)); err != nil {
		t.Fatal(err)
	}
}

func TestRunning(t *testing.T) {
	now := time.Now()
	old := now.Add(-time.Hour)
	a := testApp(t)
	for name, run := range map[string]runstatus.Run{
		"stuck":  {StartedAt: old, Deadline: &old, Outcome: runstatus.OutcomeRunning},
		"queued": {StartedAt: now, Outcome: runstatus.OutcomeQueued},
		"going":  {StartedAt: now, Outcome: runstatus.OutcomeSuccess},
	} {
		writeUntrusted(t, a, name, "")
		if run.Ended() {
			recordRan(t, a, name, run)
		} else {
			nowGoes(t, a, name, run)
		}
	}
	if busy := evaluating.Now(a.graph.whatRuns()); busy != "" {
		t.Fatalf("stuck or queued: %q", busy)
	}
	waits := testApp(t)
	writeUntrusted(t, waits, "queued", "")
	nowGoes(t, waits, "queued", runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeQueued})
	if busy := evaluating.Now(waits.graph.whatRuns()); busy != "queued waits for its turn to run" {
		t.Fatalf("one in line, behind none that's stuck: %q", busy)
	}
	nowGoes(t, a, "going", runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeRunning})
	if busy := evaluating.Now(a.graph.whatRuns()); busy != "going is running" {
		t.Fatalf("one running: %q", busy)
	}
}
