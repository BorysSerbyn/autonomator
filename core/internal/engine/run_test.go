package engine_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

// Queued routines take turns, shown as queued while they wait; a parallel
// routine runs meanwhile.
func TestQueueAndParallel(t *testing.T) {
	gate := make(chan struct{})
	a, set := enginetest.Fixture(t, map[string]string{"first": "queue", "second": "queue", "side": "parallel"},
		map[string]chan struct{}{"first": gate})
	first := enginetest.Start(t, a, set, "first")
	enginetest.WaitOutcome(t, a, "first", runstatus.OutcomeRunning)
	second := enginetest.Start(t, a, set, "second")
	enginetest.WaitOutcome(t, a, "second", runstatus.OutcomeQueued)
	if r := enginetest.LastRun(a, "second"); r.QueuedAt == nil {
		t.Fatal("queued run without queuedAt")
	}
	select {
	case err := <-enginetest.Start(t, a, set, "side"):
		if err != nil {
			t.Fatalf("side: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a parallel routine waited for the queue")
	}
	close(gate)
	for _, done := range []chan error{first, second} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("queued run: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("queued runs didn't finish")
		}
	}
	if r := enginetest.LastRun(a, "second"); r.QueuedAt == nil || r.StartedAt.Before(*r.QueuedAt) {
		t.Fatalf("second's record: %+v", r)
	}
}

// A scheduled run that only gets its turn after its occurrence went stale (waiting
// behind a run elsewhere) is recorded as missed, not run late.
func TestStaleAfterWaiting(t *testing.T) {
	gate := make(chan struct{})
	a, set := enginetest.Fixture(t, map[string]string{"manual": "queue", "sched": "queue"}, map[string]chan struct{}{"manual": gate})
	manual := enginetest.Start(t, a, set, "manual")
	enginetest.WaitOutcome(t, a, "manual", runstatus.OutcomeRunning)
	r, _ := set.Find("sched")
	done := make(chan error, 1)
	go func() {
		_, err := a.Execute(context.Background(), set, r, engine.RunOptions{StaleAfter: time.Now().Add(300 * time.Millisecond)})
		done <- err
	}()
	enginetest.WaitOutcome(t, a, "sched", runstatus.OutcomeQueued)
	time.Sleep(400 * time.Millisecond)
	close(gate)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "missed") {
		t.Fatalf("stale run: %v", err)
	}
	if run := enginetest.LastRun(a, "sched"); run.Outcome != runstatus.OutcomeMissed {
		t.Fatalf("recorded %+v", run)
	}
	if err := <-manual; err != nil {
		t.Fatalf("manual run: %v", err)
	}
}

// A cancelled run (the scheduler stopping) says so in plain words.
func TestInterruptedReason(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	a, set := enginetest.Fixture(t, map[string]string{"long": "queue"}, map[string]chan struct{}{"long": gate})
	r, _ := set.Find("long")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := a.Execute(ctx, set, r, engine.RunOptions{})
		done <- err
	}()
	enginetest.WaitOutcome(t, a, "long", runstatus.OutcomeRunning)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run returned %v", err)
	}
	if run := enginetest.LastRun(a, "long"); run.Outcome != runstatus.OutcomeFailed || !strings.Contains(run.Reason, "interrupted") {
		t.Fatalf("recorded %+v", run)
	}
}

// A cancelled run whose backend ends with an error of its own (an agent CLI
// killed with it: "signal: killed") is interrupted too, not a failure in the
// backend's words.
func TestInterruptedWhateverTheBackendSays(t *testing.T) {
	gate := make(chan struct{})
	defer close(gate)
	a, set := enginetest.Fixture(t, map[string]string{"long": "queue"}, nil)
	enginetest.UseBackend(t, &enginetest.Backend{Gates: map[string]chan struct{}{"long": gate}, KilledErr: errors.New("claude: signal: killed")})
	r, _ := set.Find("long")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := a.Execute(ctx, set, r, engine.RunOptions{})
		done <- err
	}()
	enginetest.WaitOutcome(t, a, "long", runstatus.OutcomeRunning)
	cancel()
	if err := <-done; err == nil {
		t.Fatal("a cancelled run ended without an error")
	}
	if run := enginetest.LastRun(a, "long"); !strings.Contains(run.Reason, "interrupted") {
		t.Fatalf("recorded %+v", run)
	}
}

// The llm.backend setting offers exactly the registered engine.Backends, and each
// is complete.
func TestBackendSettingMatchesRegistry(t *testing.T) {
	for name, b := range engine.Backends {
		if b.New == nil || b.AgentModel == nil || b.Ready == nil {
			t.Errorf("backend %s is missing New, AgentModel or Ready", name)
		}
	}
	def, ok := settings.Lookup("llm.backend")
	if !ok {
		t.Fatal("llm.backend not registered")
	}
	var names []string
	for n := range engine.Backends {
		names = append(names, n)
	}
	slices.Sort(names)
	enum := slices.Sorted(slices.Values(def.Enum))
	if !slices.Equal(names, enum) || !slices.Contains(enum, def.Default.(string)) {
		t.Fatalf("Backends %v vs setting enum %v (default %v)", names, enum, def.Default)
	}
}

// failingBackend fails every run.
type failingBackend struct{}

func (failingBackend) Name() string { return "fake" }

func (failingBackend) Run(context.Context, agent.Job) (*agent.Output, error) {
	return nil, errors.New("the model fell over")
}

func TestTurningRedNotifiesOnce(t *testing.T) {
	a, set := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
	r, _ := set.Find("r")
	a.NotifyTurnedRed(time.Now())
	run := func(b agent.Backend, opts engine.RunOptions) {
		enginetest.UseBackend(t, b)
		_, _ = a.Execute(context.Background(), set, r, opts)
	}
	run(failingBackend{}, engine.RunOptions{})
	n := redNotifications(t, a, 1)[0]
	if last := enginetest.LastRun(a, "r"); n.Kind != notifications.KindFailure || n.Title != "r failed" ||
		!strings.Contains(n.Body, "fell over") || n.Routine != "r" || n.Hook || last == nil || n.Run != last.ID {
		t.Fatalf("notification: %+v", n)
	}
	_ = runstatus.Record(a.Layout.RunStatus(), "r", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning}, time.Now())
	a.NotifyTurnedRed(time.Now())
	run(failingBackend{}, engine.RunOptions{})
	redNotifications(t, a, 1)
	enginetest.Load(t, a.Layout.Config()).NotifyTurnedRed(time.Now())
	redNotifications(t, a, 1)
	run(&enginetest.Backend{}, engine.RunOptions{})
	run(failingBackend{}, engine.RunOptions{})
	redNotifications(t, a, 2)
	run(&enginetest.Backend{}, engine.RunOptions{})
	run(failingBackend{}, engine.RunOptions{DryRun: true})
	redNotifications(t, a, 2)
	enginetest.Set(t, a.Layout.Config(), "runs.failure-notifications", "false")
	run(failingBackend{}, engine.RunOptions{})
	redNotifications(t, a, 2)
}

func redNotifications(t *testing.T, a *engine.App, want int) []notifications.Notification {
	t.Helper()
	f, _ := notifications.Load(a.Layout.Notifications())
	if len(f.Notifications) != want {
		t.Fatalf("%d notifications, want %d: %+v", len(f.Notifications), want, f.Notifications)
	}
	return f.Notifications
}

func TestWhatWasRedBeforeIsntNotified(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	failed := runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeFailed, Reason: "boom"}
	_ = runstatus.Record(a.Layout.RunStatus(), "r", failed, time.Now())
	a.NotifyTurnedRed(time.Now())
	redNotifications(t, a, 0)
	for _, enabled := range []bool{false, true} {
		_ = runstatus.Sync(a.Layout.RunStatus(), map[string]runstatus.Setup{"r": {Enabled: enabled}}, time.Now())
		a.NotifyTurnedRed(time.Now())
	}
	redNotifications(t, a, 0)
	_ = runstatus.Record(a.Layout.RunStatus(), "s", failed, time.Now())
	a.NotifyTurnedRed(time.Now())
	redNotifications(t, a, 1)
}

func TestTurningRedForAnyReason(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	now := time.Now()
	a.NotifyTurnedRed(now)
	enginetest.AddWatcher(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n", true)
	st := settings.Store{Path: a.Layout.Config(), Extra: settings.WatcherSettings("cal")}
	if _, err := st.Set("watchers.cal.enabled", "false"); err != nil {
		t.Fatal(err)
	}
	_ = runstatus.Sync(a.Layout.RunStatus(), map[string]runstatus.Setup{
		"broken": {Enabled: true, Problem: "its file doesn't parse"},
		"h":      {Enabled: true, Hook: true, Watcher: "keys", WatcherProblem: "keys is failing: gone"},
		"m":      {Enabled: true, Hook: true, Watcher: "cal", WatcherProblem: "cal is paused"},
	}, now)
	a.NotifyTurnedRed(now)
	byTitle := map[string]notifications.Notification{}
	for _, n := range redNotifications(t, a, 2) {
		byTitle[n.Title] = n
	}
	if n := byTitle["broken can't be scheduled"]; n.Routine != "broken" || n.Run != "" || n.Body != "its file doesn't parse" {
		t.Fatalf("routine's: %+v", byTitle)
	}
	if n := byTitle["keys is failing: gone (h listens to it)"]; n.Watcher != "keys" || n.Routine != "" {
		t.Fatalf("watcher's: %+v", byTitle)
	}
}

// A routine that saves its sessions without a folder works in a folder of its
// own that's kept, recorded with the run: its session resumes from there.
// Turning saving off again doesn't change what it was trusted with.
func TestSessionWithoutFolder(t *testing.T) {
	a, set := enginetest.Fixture(t, map[string]string{"sweep": "queue"}, nil)
	r, _ := set.Find("sweep")
	before, _ := a.RoutineConfig(r)
	enginetest.Set(t, a.Layout.Config(), "routines.sweep.session", "save", r.Settings()...)
	jobs := make(chan agent.Job, 1)
	enginetest.UseBackend(t, &enginetest.Backend{Jobs: jobs})
	a = enginetest.Load(t, a.Layout.Config())
	if err := <-enginetest.Start(t, a, set, "sweep"); err != nil {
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
	after, _ := a.RoutineConfig(r)
	if !engine.SurfaceOf(r, before).Equal(engine.SurfaceOf(r, after)) {
		t.Error("saving its session changed what it's trusted with")
	}
}

// A backend whose CLI picks the session ID (as codex does) gets none from the
// app; the ID it reports is recorded with the run, and so is the backend
// that resumes it.
func TestBackendPicksSessionID(t *testing.T) {
	a, set := enginetest.Fixture(t, map[string]string{"sweep": "queue"}, nil)
	r, _ := set.Find("sweep")
	enginetest.Set(t, a.Layout.Config(), "routines.sweep.session", "save", r.Settings()...)
	jobs := make(chan agent.Job, 2)
	enginetest.UseBackend(t, &enginetest.Backend{Jobs: jobs, SessionID: "019a7c3e-thread"})
	a = enginetest.Load(t, a.Layout.Config())
	if err := <-enginetest.Start(t, a, set, "sweep"); err != nil {
		t.Fatal(err)
	}
	if j := <-jobs; j.SessionID != "" || !j.SaveSession {
		t.Errorf("job: save %v, session %q (the CLI picks it)", j.SaveSession, j.SessionID)
	}
	if run := enginetest.LastRun(a, "sweep"); run == nil || run.SessionID != "019a7c3e-thread" || run.Backend != "fake" {
		t.Errorf("last run: %+v", run)
	}
	list, _ := history.List(a.Layout.History(), history.Filter{})
	if len(list) != 1 || list[0].SessionID != "019a7c3e-thread" || list[0].Backend != "fake" {
		t.Errorf("history: %+v", list)
	}

	// A dry run keeps no session, whoever would pick its ID.
	if _, err := a.Execute(context.Background(), set, r, engine.RunOptions{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	if j := <-jobs; j.SaveSession || j.SessionID != "" {
		t.Errorf("dry run job keeps a session: %+v", j)
	}
}

// failsOnce is a backend whose first run fails as a dropped connection does.
type failsOnce struct {
	enginetest.Backend
	runs int
}

func (b *failsOnce) Run(ctx context.Context, j agent.Job) (*agent.Output, error) {
	b.runs++
	if b.runs == 1 {
		return nil, errors.New("read tcp: connection reset by peer")
	}
	return b.Backend.Run(ctx, j)
}

// A run the computer's sleep cut off runs again, once, and is recorded as how
// the second attempt ended; without the sleep, the failure stands.
func TestRunCutOffBySleepRunsAgain(t *testing.T) {
	for _, sleep := range []bool{true, false} {
		t.Run(map[bool]string{true: "slept", false: "awake"}[sleep], func(t *testing.T) {
			a, set := enginetest.Fixture(t, map[string]string{"r": "queue"}, nil)
			b := &failsOnce{}
			enginetest.UseBackend(t, b)
			if sleep {
				engine.FakeSleep(t)
			}
			r, _ := set.Find("r")
			_, err := a.Execute(context.Background(), set, r, engine.RunOptions{})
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
