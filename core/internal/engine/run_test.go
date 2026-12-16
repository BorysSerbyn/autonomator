package engine_test

import (
	"context"
	"errors"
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
	r, _ := a.Runnable("r")
	run := func(b llm.Runner, opts engine.RunOptions) {
		use(b)
		_, _ = a.Run(context.Background(), r, opts)
	}
	run(failingBackend{}, engine.RunOptions{})
	n := redNotifications(t, a, 1)[0]
	if last := enginetest.LastRun(a, "r"); n.Source != notifications.SourceSystem || n.Title != "r failed" ||
		!strings.Contains(n.Body, "fell over") || n.Hook != "r" || last == nil || n.Run != last.ID {
		t.Fatalf("notification: %+v", n)
	}
	_ = runstatus.Record(a.Layout.RunFacts(), "r", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning})
	_ = a.Changed()
	run(failingBackend{}, engine.RunOptions{})
	redNotifications(t, a, 1)
	_ = enginetest.Load(t, a.Layout.Config()).Changed()
	redNotifications(t, a, 1)
	run(&enginetest.Backend{}, engine.RunOptions{})
	n = redNotifications(t, a, 2)[1]
	if last := enginetest.LastRun(a, "r"); n.Source != notifications.SourceSystem || n.Title != "r recovered" || n.Hook != "r" || n.Run != last.ID || n.Action != "show-run" {
		t.Fatalf("recovery: %+v", n)
	}
	_ = a.Changed()
	redNotifications(t, a, 2)
	run(failingBackend{}, engine.RunOptions{})
	redNotifications(t, a, 3)
	run(&enginetest.Backend{}, engine.RunOptions{})
	run(failingBackend{}, engine.RunOptions{DryRun: true})
	redNotifications(t, a, 4)
	enginetest.Set(t, a.Layout.Config(), "runs.failure-notifications", "false")
	run(failingBackend{}, engine.RunOptions{})
	run(&enginetest.Backend{}, engine.RunOptions{})
	redNotifications(t, a, 4)
}

func TestPausingARedRoutineIsNoRecovery(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	switching(t)(failingBackend{})
	enginetest.Daemon(t, a.Layout.Config())
	r, _ := a.Runnable("r")
	_, _ = a.Run(context.Background(), r, engine.RunOptions{})
	redNotifications(t, a, 1)
	if err := a.SetEnabled(r, false); err != nil {
		t.Fatal(err)
	}
	if err := a.Changed(); err != nil {
		t.Fatal(err)
	}
	if n := redNotifications(t, a, 1)[0]; n.Title != "r failed" {
		t.Fatalf("%+v", n)
	}
}

func TestRecoveryIsAGoodRunAfterANotifiedRed(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	use := switching(t)
	enginetest.Daemon(t, a.Layout.Config())
	r, _ := a.Runnable("r")
	run := func(b llm.Runner) {
		use(b)
		_, _ = a.Run(context.Background(), r, engine.RunOptions{})
	}
	run(failingBackend{})
	redNotifications(t, a, 1)
	if err := runstatus.ResetHealth(a.Layout.RunFacts(), []string{"r"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := a.Changed(); err != nil {
		t.Fatal(err)
	}
	if s, err := a.Status(context.Background()); err != nil || s.Entries[0].Health == runstatus.HealthError {
		t.Fatalf("still red: %v", err)
	}
	redNotifications(t, a, 1)
	run(failingBackend{})
	run(&enginetest.Backend{})
	if n := redNotifications(t, a, 3)[2]; n.Title != "r recovered" {
		t.Fatalf("%+v", n)
	}
}

func redNotifications(t *testing.T, a *engine.App, want int) []notifications.Notification {
	t.Helper()
	f, _ := notifications.Load(a.Layout.Notifications())
	if len(f.Notifications) != want {
		t.Fatalf("%d notifications, want %d: %+v", len(f.Notifications), want, f.Notifications)
	}
	return f.Notifications
}

func TestSessionWithoutFolder(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"sweep": "queue"}, nil)
	x, _ := a.Runnable("sweep")
	before, _ := a.Approval(x)
	enginetest.Set(t, a.Layout.Config(), "routines.sweep.session", "save", x.Settings()...)
	jobs := make(chan llm.Job, 1)
	enginetest.UseBackend(t, &enginetest.Backend{Jobs: jobs})
	a = enginetest.Load(t, a.Layout.Config())
	if err := <-enginetest.Start(t, a, "sweep"); err != nil {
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
	x, _ = a.Runnable("sweep")
	if after, _ := a.Approval(x); !before.Equal(after) {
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
			r, _ := a.Runnable("r")
			_, err := a.Run(context.Background(), r, engine.RunOptions{})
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
	x, err := a.Runnable("r")
	if err != nil {
		t.Fatal(err)
	}
	enginetest.UsePlanUsage(usage.Limit{Kind: "session", Percent: 95, ResetsAt: time.Now().Add(time.Hour)})
	if w := a.UsageWarning(context.Background(), x, time.Now()); !strings.Contains(w, "95%") {
		t.Fatalf("past the limit: %q", w)
	}
}

func TestWhatWaitedBehindAnInterruptedRun(t *testing.T) {
	engine.FastPolls(t)
	gate := make(chan struct{})
	defer close(gate)
	a := enginetest.Fixture(t, map[string]string{"manual": "queue", "sched": "queue"}, map[string]chan struct{}{"manual": gate})
	execute := func(ctx context.Context, name string, o engine.RunOptions) chan error {
		r, _ := a.Runnable(name)
		done := make(chan error, 1)
		go func() {
			_, err := a.Run(ctx, r, o)
			done <- err
		}()
		return done
	}
	ctx, cancel := context.WithCancel(context.Background())
	manual := execute(ctx, "manual", engine.RunOptions{})
	enginetest.WaitOutcome(t, a, "manual", runstatus.OutcomeRunning)
	sched := execute(context.Background(), "sched", engine.RunOptions{StaleAfter: time.Now().Add(30 * time.Millisecond)})
	enginetest.WaitOutcome(t, a, "sched", runstatus.OutcomeQueued)
	time.Sleep(40 * time.Millisecond)
	cancel()
	if err := <-manual; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run returned %v", err)
	}
	if run := enginetest.LastRun(a, "manual"); run.Outcome != runstatus.OutcomeFailed || !strings.Contains(run.Reason, "interrupted") {
		t.Fatalf("recorded %+v", run)
	}
	if err := <-sched; err == nil || !strings.Contains(err.Error(), "missed") {
		t.Fatalf("stale run: %v", err)
	}
	if run := enginetest.LastRun(a, "sched"); run.Outcome != runstatus.OutcomeMissed {
		t.Fatalf("recorded %+v", run)
	}
}

func TestStopEndsEveryRunThatBeganBeforeIt(t *testing.T) {
	engine.StopPolls(t, 200*time.Millisecond)
	gate := make(chan struct{})
	a := enginetest.Fixture(t, map[string]string{"manual": "queue"}, map[string]chan struct{}{"manual": gate})
	r, _ := a.Runnable("manual")
	ended := make(chan error, 2)
	start := func() {
		go func() {
			_, err := a.Run(context.Background(), r, engine.RunOptions{})
			ended <- err
		}()
	}
	start()
	enginetest.WaitRun(t, a, "manual", "running at its backend", func(run runstatus.Run) bool {
		return run.Outcome == runstatus.OutcomeRunning && run.Backend != ""
	})
	engine.FastPolls(t)
	start()
	enginetest.WaitOutcome(t, a, "manual", runstatus.OutcomeQueued)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if outcome, _, err := a.Stop(ctx, "manual"); err != nil || outcome != runstatus.OutcomeStopped {
		t.Fatalf("stop: %s %v", outcome, err)
	}
	defer close(gate)
	for range 2 {
		select {
		case err := <-ended:
			if !errors.Is(err, engine.ErrStopped) {
				t.Fatalf("a run ended with %v", err)
			}
		case <-ctx.Done():
			t.Fatal("the run whose watch polls last ran on")
		}
	}
}

func TestStartingAnswersOnceRunStatusShowsTheRun(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	_ = runstatus.Record(a.Layout.RunFacts(), "r", runstatus.Run{StartedAt: time.Now().Add(-time.Hour), Outcome: runstatus.OutcomeSuccess})
	err := a.Started("r", func() (<-chan struct{}, error) {
		go func() {
			time.Sleep(200 * time.Millisecond)
			_ = runstatus.Record(a.Layout.RunFacts(), "r", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning})
		}()
		return make(chan struct{}), nil
	})
	if last := enginetest.LastRun(a, "r"); err != nil || last == nil || last.Outcome != runstatus.OutcomeRunning {
		t.Fatalf("it answered before the run showed: %+v %v", last, err)
	}
	ended := make(chan struct{})
	close(ended)
	if err := a.Started("r", func() (<-chan struct{}, error) { return ended, nil }); err != nil {
		t.Fatal(err)
	}
}
