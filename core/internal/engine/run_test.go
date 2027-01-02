package engine_test

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type failingBackend struct{}

func (failingBackend) Name() string { return "fake" }

func (failingBackend) Run(context.Context, llm.Job) (*llm.Output, error) {
	return nil, errors.New("the model fell over")
}

type switched struct{ cur atomic.Pointer[llm.Runner] }

func (*switched) Name() string { return "fake" }

func (s *switched) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	return (*s.cur.Load()).Run(ctx, j)
}

func switching(t *testing.T) func(llm.Runner) {
	s := &switched{}
	s.use(&enginetest.Backend{})
	enginetest.UseBackend(t, s)
	return s.use
}

func (s *switched) use(r llm.Runner) { s.cur.Store(&r) }

func TestTurningRedNotifiesOnce(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	use := switching(t)
	enginetest.Daemon(t, a.Layout.Config())
	r, _ := a.InstalledAutomation("r")
	run := func(b llm.Runner, dryRun bool) {
		use(b)
		_, _ = a.RunByDaemon(context.Background(), engine.RunAsked{Name: r.Name(), DryRun: dryRun}, io.Discard)
	}
	run(failingBackend{}, false)
	n := redNotifications(t, a, 1)[0]
	if last := enginetest.LastRun(a, "r"); n.Source != notifications.SourceSystem || n.Title != "r failed" ||
		!strings.Contains(n.Body, "fell over") || n.Hook != "r" || last == nil || n.Run != last.ID {
		t.Fatalf("notification: %+v", n)
	}
	run(failingBackend{}, false)
	redNotifications(t, a, 1)
	enginetest.FilesChanged(t, enginetest.Load(t, a.Layout.Config()))
	redNotifications(t, a, 1)
	run(&enginetest.Backend{}, false)
	n = redNotifications(t, a, 2)[1]
	if last := enginetest.LastRun(a, "r"); n.Source != notifications.SourceSystem || n.Title != "r recovered" || n.Hook != "r" || n.Run != last.ID || n.Action != "show-run" {
		t.Fatalf("recovery: %+v", n)
	}
	enginetest.FilesChanged(t, a)
	redNotifications(t, a, 2)
	run(failingBackend{}, false)
	redNotifications(t, a, 3)
	run(&enginetest.Backend{}, false)
	run(failingBackend{}, true)
	redNotifications(t, a, 4)
	enginetest.Set(t, a.Layout.Config(), "runs.failure-notifications", "false")
	run(failingBackend{}, false)
	run(&enginetest.Backend{}, false)
	redNotifications(t, a, 4)
}

func TestPausingARedRoutineIsNoRecovery(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	switching(t)(failingBackend{})
	enginetest.Daemon(t, a.Layout.Config())
	r, _ := a.InstalledAutomation("r")
	_, _ = a.RunByDaemon(context.Background(), engine.RunAsked{Name: r.Name()}, io.Discard)
	redNotifications(t, a, 1)
	if _, err := a.SetEnabled(r.Store(), r.Name(), false); err != nil {
		t.Fatal(err)
	}
	enginetest.FilesChanged(t, a)
	if n := redNotifications(t, a, 1)[0]; n.Title != "r failed" {
		t.Fatalf("%+v", n)
	}
}

func TestRecoveryIsAGoodRunAfterANotifiedRed(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	use := switching(t)
	enginetest.Daemon(t, a.Layout.Config())
	r, _ := a.InstalledAutomation("r")
	run := func(b llm.Runner) {
		use(b)
		_, _ = a.RunByDaemon(context.Background(), engine.RunAsked{Name: r.Name()}, io.Discard)
	}
	run(failingBackend{})
	redNotifications(t, a, 1)
	run(failingBackend{})
	redNotifications(t, a, 1)
	run(&enginetest.Backend{})
	if n := redNotifications(t, a, 2)[1]; n.Title != "r recovered" {
		t.Fatalf("%+v", n)
	}
}

func redNotifications(t *testing.T, a *engine.CommandsOwn, want int) []notifications.Standing {
	t.Helper()
	f := enginetest.Notified(t, a, want)
	if len(f.Notifications) != want {
		t.Fatalf("%d notifications, want %d: %+v", len(f.Notifications), want, f.Notifications)
	}
	return f.Notifications
}

func TestSessionWithoutFolder(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"sweep": "queue"}, nil)
	jobs := make(chan llm.Job, 1)
	enginetest.UseBackend(t, &enginetest.Backend{Jobs: jobs})
	enginetest.Daemon(t, a.Layout.Config())
	if _, err := a.SetSetting("automations.sweep.session", "save"); err != nil {
		t.Fatal(err)
	}
	if err := <-enginetest.RunByDaemon(a, "sweep"); err != nil {
		t.Fatal(err)
	}
	want := a.Layout.SessionFolder("sweep")
	if j := <-jobs; j.Folder != want || j.SessionID == "" || !j.SaveSession {
		t.Errorf("ran in %q with session %q, want %s", j.Folder, j.SessionID, want)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Errorf("its folder isn't kept: %v", err)
	}
	if run := enginetest.LastRun(a, "sweep"); run == nil || run.Folder != want || run.SessionID == "" {
		t.Errorf("last run: %+v", run)
	}
	if list, _ := history.List(a.Layout.History(), history.Filter{}); len(list) != 1 || list[0].Folder != want {
		t.Errorf("history: %+v", list)
	}
	x, _ := a.InstalledAutomation("sweep")
	if why, err := a.Untrusted(x.Store(), x.Name()); err != nil || !why.IsZero() {
		t.Error("saving its session changed what it's trusted with")
	}
}

type failsOnce struct {
	enginetest.Backend
	runs int
}

func (b *failsOnce) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	b.runs++
	if b.runs == 1 {
		return nil, errors.New("read tcp: connection reset by peer")
	}
	return b.Backend.Run(ctx, j)
}

func TestRunCutOffBySleepRunsAgain(t *testing.T) {
	for _, sleep := range []bool{true, false} {
		t.Run(map[bool]string{true: "slept", false: "awake"}[sleep], func(t *testing.T) {
			a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
			b := &failsOnce{}
			enginetest.UseBackend(t, b)
			if sleep {
				engine.FakeSleep(t)
			}
			enginetest.Daemon(t, a.Layout.Config())
			_, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: "r"}, io.Discard)
			run := enginetest.LastRun(a, "r")
			switch {
			case sleep && (err != nil || b.runs != 2 || run.Outcome != runstatus.OutcomeSuccess):
				t.Fatalf("err %v, %d runs, recorded %+v", err, b.runs, run)
			case !sleep && (err == nil || b.runs != 1 || run.Outcome != runstatus.OutcomeFailed):
				t.Fatalf("err %v, %d runs, recorded %+v", err, b.runs, run)
			}
		})
	}
}

func TestCatchingUpWarnsPastTheUsageLimit(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	enginetest.UsePlanUsage(t, usage.Limit{Kind: "session", Percent: 95, ResetsAt: time.Now().Add(time.Hour)})
	engine.MeasureUsage(t)
	enginetest.Daemon(t, a.Layout.Config())
	if _, err := a.SetSetting("automations.r.each-run", "stands-alone"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Usage(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if p, err := a.PlanCatchUp("r", engine.Backfill{}, true, time.Now()); err != nil || !strings.Contains(p.Warning, "95%") {
		t.Fatalf("past the limit: %+v %v", p, err)
	}
}

func TestStopEndsOneRunTheFirstAndAllOfThemIfAsked(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	a := enginetest.Fixture(t, map[string]string{"manual": "queue"}, map[string]chan struct{}{"manual": gate})
	enginetest.Daemon(t, a.Layout.Config())
	ended := make(chan error, 3)
	start := func() {
		go func() {
			_, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: "manual"}, io.Discard)
			ended <- err
		}()
	}
	runs := func() {
		t.Helper()
		enginetest.WaitRun(t, a, "manual", "running at its backend", func(run runstatus.Run) bool {
			return run.Outcome == runstatus.OutcomeRunning && run.Backend != ""
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stops := func(all bool, many int) {
		t.Helper()
		if out, err := a.Stop(ctx, "manual", all); err != nil || out.Outcome != runstatus.OutcomeStopped {
			t.Fatalf("stop: %+v %v", out, err)
		}
		for range many {
			select {
			case err := <-ended:
				if err == nil || !strings.Contains(err.Error(), "stopped on request") {
					t.Fatalf("a run ended with %v", err)
				}
			case <-ctx.Done():
				t.Fatal("a run that began before the stop ran on")
			}
		}
	}
	start()
	runs()
	start()
	time.Sleep(100 * time.Millisecond)
	stops(false, 1)
	runs()
	start()
	time.Sleep(100 * time.Millisecond)
	stops(true, 2)
	if run := enginetest.LastRun(a, "manual"); run.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("recorded %+v", run)
	}
}

func TestStartingAnswersOnceTheRunBegins(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, map[string]chan struct{}{"r": gate})
	enginetest.Daemon(t, a.Layout.Config())
	if _, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: "r", Detach: true}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if run := enginetest.LastRun(a, "r"); run == nil || run.Outcome != runstatus.OutcomeRunning {
		t.Fatalf("start answered before its run was the last one: %+v", run)
	}
}
