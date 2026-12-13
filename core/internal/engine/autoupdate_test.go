package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestAutoUpdatePass(t *testing.T) {
	a := testApp(t)
	t.Setenv("INVOCATION_ID", "")
	origAuto, origBlocked, origCmd, origVersion := autoUpdates, autoBlocked, updateCommand, product.Version
	t.Cleanup(func() {
		autoUpdates, autoBlocked, updateCommand, product.Version = origAuto, origBlocked, origCmd, origVersion
	})
	autoUpdates, product.Version = true, "1.0.0"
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
	if err := update.RecordCheck(a.Layout.UpdateAuto(), "v2.0.0", true, nil, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	u := newAutoUpdater()
	state := func() update.AutoState {
		t.Helper()
		st, err := update.LoadAuto(a.Layout.UpdateAuto())
		if err != nil {
			t.Fatal(err)
		}
		return st
	}

	running := runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeRunning}
	if err := runstatus.Record(a.Layout.RunStatus(), "standup", runstatus.Shown{Section: "routines", SectionTitle: "Routine", Noun: "routine", Icon: "clock"}, running, now); err != nil {
		t.Fatal(err)
	}
	u.pass(context.Background(), a, now)
	if len(started) != 0 || !strings.Contains(state().WaitingSays.String(), "busy-running standup") {
		t.Fatalf("while running: started %v, %+v", started, state())
	}
	finished := now
	running.Outcome, running.FinishedAt = runstatus.OutcomeSuccess, &finished
	if err := runstatus.Record(a.Layout.RunStatus(), "standup", runstatus.Shown{Section: "routines", SectionTitle: "Routine", Noun: "routine", Icon: "clock"}, running, now); err != nil {
		t.Fatal(err)
	}

	blocked = "a development build"
	u.pass(context.Background(), a, now)
	if len(started) != 0 {
		t.Fatalf("blocked: started %v", started)
	}
	blocked = ""

	u.pass(context.Background(), a, now)
	u.pass(context.Background(), a, now.Add(time.Minute))
	if len(started) != 1 || !strings.Contains(strings.Join(started[0], " "), AutoUpdateEnv+"=1") || state().Tried != "v2.0.0" {
		t.Fatalf("quiet: started %v, %+v", started, state())
	}
	if st := state(); st.WaitingSays.Kind != "waiting-retry" {
		t.Fatalf("after a try: %+v", st)
	}

	startErr = errors.New("no executable")
	u.pass(context.Background(), a, now.Add(25*time.Hour))
	f, err := notifications.Load(a.Layout.Notifications())
	if err != nil {
		t.Fatal(err)
	}
	list := f.Notifications
	if len(started) != 2 || len(list) != 1 || list[0].Action != "show-updates" || list[0].Says.String() != "update-failed v2.0.0 " ||
		list[0].BodySays.Arg(0) != "automatic" {
		t.Fatalf("couldn't start: started %v, %+v", started, list)
	}
}

func TestRunning(t *testing.T) {
	now := time.Now()
	old := now.Add(-time.Hour)
	s := &runstatus.Status{
		Entries: []runstatus.Entry{
			{Name: "a", LastRun: &runstatus.Run{StartedAt: old, Deadline: &old, Outcome: runstatus.OutcomeRunning}},
			{Name: "b", LastRun: &runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeQueued}},
		},
	}
	if busy := running(s, now); !busy.IsZero() {
		t.Fatalf("stuck or queued: %q", busy)
	}
	s.Entries = []runstatus.Entry{{Name: "h", LastRun: &runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeRunning}}}
	if busy := running(s, now); busy.String() != "busy-running h" {
		t.Fatalf("a hook running: %q", busy)
	}
}
