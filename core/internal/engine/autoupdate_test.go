package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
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
	install := func() {
		t.Helper()
		_ = installUpdate(context.Background(), a)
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

	install()
	install()
	if len(started) != 1 || !strings.Contains(strings.Join(started[0], " "), AutoUpdateEnv+"=1") {
		t.Fatalf("quiet: started %v", started)
	}

	startErr = errors.New("no executable")
	long := now.Add(-25 * time.Hour)
	if err := atomicfile.WriteJSON(a.Layout.UpdateProgress(), update.Progress{Tag: "v2.0.0", StartedAt: long, UpdatedAt: long, FinishedAt: &long, Error: "it failed"}); err != nil {
		t.Fatal(err)
	}
	install()
	list := ok(a.Notifications())(t).Notifications
	if len(started) != 2 || len(list) != 1 || list[0].Action != "show-updates" || !strings.Contains(list[0].Title, "v2.0.0") ||
		!strings.Contains(list[0].Body, "keeps working") {
		t.Fatalf("couldn't start: started %v, %+v", started, list)
	}
	install()
	if len(started) != 2 || !strings.Contains(waiting(), "didn't finish") {
		t.Fatalf("after it couldn't start: started %v, waiting %q", started, waiting())
	}
}

func TestRunning(t *testing.T) {
	now := time.Now()
	old := now.Add(-time.Hour)
	s := &runstatus.Facts{Hooks: map[string]runstatus.Ran{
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
