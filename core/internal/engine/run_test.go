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
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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
	run := func(b llm.Runner, opts engine.RunOptions) {
		use(b)
		_, _ = a.Run(context.Background(), r.Name(), opts)
	}
	run(failingBackend{}, engine.RunOptions{})
	n := redNotifications(t, a, 1)[0]
	if last := enginetest.LastRun(a, "r"); n.Source != notifications.SourceSystem || n.Title != "r failed" ||
		!strings.Contains(n.Body, "fell over") || n.Hook != "r" || last == nil || n.Run != last.ID {
		t.Fatalf("notification: %+v", n)
	}
	enginetest.Record(t, a, "r", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning})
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
	r, _ := a.InstalledAutomation("r")
	_, _ = a.Run(context.Background(), r.Name(), engine.RunOptions{})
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
	r, _ := a.InstalledAutomation("r")
	run := func(b llm.Runner) {
		use(b)
		_, _ = a.Run(context.Background(), r.Name(), engine.RunOptions{})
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

func redNotifications(t *testing.T, a *engine.App, want int) []notifications.Notification {
	t.Helper()
	f := enginetest.Notified(t, a, want)
	if len(f.Notifications) != want {
		t.Fatalf("%d notifications, want %d: %+v", len(f.Notifications), want, f.Notifications)
	}
	return f.Notifications
}

func TestSessionWithoutFolder(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"sweep": "queue"}, nil)
	x, _ := a.InstalledAutomation("sweep")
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
	x, _ = a.InstalledAutomation("sweep")
	if why, err := a.Untrusted(x); err != nil || !why.IsZero() {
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
			r, _ := a.InstalledAutomation("r")
			_, err := a.Run(context.Background(), r.Name(), engine.RunOptions{})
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
	x, err := a.InstalledAutomation("r")
	if err != nil {
		t.Fatal(err)
	}
	enginetest.Set(t, a.Layout.Config(), "routines.r.each-run", "stands-alone", x.Settings()...)
	a.LoadInstallations()
	enginetest.UsePlanUsage(usage.Limit{Kind: "session", Percent: 95, ResetsAt: time.Now().Add(time.Hour)})
	if err := a.ReadUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p, err := a.PlanCatchUp("r", engine.Backfill{}, true, time.Now()); err != nil || !strings.Contains(p.Warning, "95%") {
		t.Fatalf("past the limit: %+v %v", p, err)
	}
}

func TestTheUsageLimitHoldsBackWhatComesDueOnceItsReadingSaysSo(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	ctx := context.Background()
	due := func() engine.RunOptions {
		return engine.RunOptions{Occurrence: occurrence.At("r", occurrence.OnEvent, time.Now())}
	}
	enginetest.UsePlanUsage(usage.Limit{Kind: "session", Percent: 95, ResetsAt: time.Now().Add(time.Hour)})
	if _, err := a.Run(ctx, "r", due()); err != nil {
		t.Fatalf("held back before the usage was read: %v", err)
	}
	if err := a.ReadUsage(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(ctx, "r", due()); err == nil || !strings.Contains(err.Error(), "skipped: the Claude plan's 5-hour usage is at 95%") {
		t.Fatalf("what came due past the limit: %v", err)
	}
	if run := enginetest.LastRun(a, "r"); run == nil || run.Outcome != runstatus.OutcomeSkipped {
		t.Fatalf("recorded as %+v", run)
	}
	ev := occurrence.Observed{ID: "e1", Type: "meeting", Stream: "cal", At: time.Now()}
	if _, err := a.Run(ctx, "r", engine.RunOptions{Occurrence: occurrence.Of("r", occurrence.OnEvent, ev)}); err == nil || !strings.Contains(err.Error(), "skipped: ") {
		t.Fatalf("an event's run past the limit: %v", err)
	}
	if _, err := a.Run(ctx, "r", engine.RunOptions{}); err != nil {
		t.Fatalf("a run started by hand was stopped: %v", err)
	}
	if _, err := a.Run(ctx, "r", engine.RunOptions{Occurrence: occurrence.At("r", occurrence.CatchUp, time.Now())}); err != nil {
		t.Fatalf("a catch-up was held back: %v", err)
	}
}

func TestTheBudgetHoldsBackWhatComesDue(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.Set(t, cfg, "llm.backend", "api")
	enginetest.Set(t, cfg, "llm.budget.window-usd", "1")
	a.LoadInstallations()
	at := time.Now().Add(-time.Hour)
	for i, run := range []struct {
		backend string
		cost    float64
	}{{"api", 1}, {"api", 0.5}, {"claude-code", 1.5}} {
		started := at.Add(time.Duration(i) * time.Minute)
		a.Archive(history.Entry{Run: runstatus.Run{ID: history.RunID("r", started), Hook: "r", Origin: occurrence.Manual, StartedAt: started, Outcome: runstatus.OutcomeSuccess}, Result: &llm.Result{Backend: run.backend, CostUSD: run.cost}})
	}
	if err := a.ReadUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, err := a.Run(context.Background(), "r", engine.RunOptions{Occurrence: occurrence.At("r", occurrence.OnEvent, time.Now())})
	if err == nil || !strings.Contains(err.Error(), "skipped: LLM spend in the last 5h is $1.50") {
		t.Fatalf("what came due over the budget: %v", err)
	}
}

func TestStopEndsEveryRunThatBeganBeforeIt(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	a := enginetest.Fixture(t, map[string]string{"manual": "queue"}, map[string]chan struct{}{"manual": gate})
	enginetest.Daemon(t, a.Layout.Config())
	ended := make(chan error, 2)
	start := func() {
		go func() {
			_, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: "manual"}, io.Discard)
			ended <- err
		}()
	}
	start()
	enginetest.WaitRun(t, a, "manual", "running at its backend", func(run runstatus.Run) bool {
		return run.Outcome == runstatus.OutcomeRunning && run.Backend != ""
	})
	start()
	time.Sleep(100 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if out, err := a.Stop(ctx, "manual"); err != nil || out.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("stop: %+v %v", out, err)
	}
	for range 2 {
		select {
		case err := <-ended:
			if err == nil || !strings.Contains(err.Error(), "stopped on request") {
				t.Fatalf("a run ended with %v", err)
			}
		case <-ctx.Done():
			t.Fatal("a run that began before the stop ran on")
		}
	}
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
	enginetest.WaitOutcome(t, a, "r", runstatus.OutcomeRunning)
}
