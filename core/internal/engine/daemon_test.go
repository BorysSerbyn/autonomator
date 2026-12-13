package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func TestWhatTheSchedulerSees(t *testing.T) {
	dir := t.TempDir()
	cfg, rd := filepath.Join(dir, "config.yaml"), filepath.Join(dir, "routines")
	_ = os.MkdirAll(rd, 0o700)
	_ = os.WriteFile(cfg, []byte("settings:\n  routines.badcron.schedule: \"61 9 * * *\"\n  routines.good.timeout: 90m\n  routines.good.effort: high\n"), 0o600)
	for name, front := range map[string]string{
		"good":     "autonomator.schedule: \"20 9 * * 1-5\"\nautonomator.timeout: 30m\n",
		"badcron":  "autonomator.schedule: \"20 9 * * 1-5\"\n",
		"typo":     "autonomator.schedul: \"20 9 * * *\"\n",
		"nofolder": "autonomator.schedule: \"20 9 * * 1-5\"\nautonomator.folder: " + filepath.Join(dir, "gone") + "\n",
		"manual":   "autonomator.effort: low\n",
	} {
		writeFile(t, filepath.Join(rd, "prompts", name+".prompt"), "---\n"+front+"---\nhi")
	}
	a, err := Load(cfg, nil, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	all, _, _ := a.Runnables()
	for _, x := range all {
		_ = a.Trust(x)
	}
	writeUntrusted(t, a, "fresh", "autonomator.schedule: \"20 9 * * 1-5\"\n")
	jobs, problems := jobsOf(t, a), statusProblems(t, a)
	if len(jobs) != 3 || jobs[0].Name != "fresh" || jobs[0].Enabled || jobs[1].Name != "good" || !jobs[1].Enabled {
		t.Fatalf("jobs = %+v", jobs)
	}
	if problems["typo"] == "" || problems["badcron"] == "" || !strings.Contains(problems["nofolder"], "folder") ||
		!strings.Contains(problems["fresh"], "automations trust fresh") || len(problems) != 4 {
		t.Fatalf("problems = %v", problems)
	}
	setups := statusOf(t, a, time.Date(2026, 11, 18, 9, 0, 0, 0, time.Local))
	if s := setups["good"]; !s.Enabled || s.NextRunAt == nil || s.NextRunAt.Format("15:04") != "09:20" {
		t.Errorf("good: %+v", s)
	}
	if s := setups["manual"]; !s.Enabled || s.NextRunAt != nil {
		t.Errorf("manual-only routines have no next run: %+v", s)
	}
	if !setups["fresh"].TurnOn || setups["nofolder"].TurnOn || setups["typo"].TurnOn {
		t.Fatalf("turn on: %+v", setups)
	}
	config := func(name string) (RunConfig, LLMConfig) {
		t.Helper()
		x, _ := a.Runnable(name)
		c, err := a.RunConfig(x)
		if err != nil {
			t.Fatal(err)
		}
		return c, *c.LLM
	}
	if c, rc := config("good"); c.Staleness != time.Hour || c.Timeout != 90*time.Minute || rc.Effort != "high" {
		t.Fatalf("settings override the file, defaults fill the rest: %+v %+v", c, rc)
	}
	if c, rc := config("manual"); c.Schedule != "" || c.Timeout != 20*time.Minute || rc.Effort != "low" {
		t.Fatalf("manual-only routine: %+v %+v", c, rc)
	}
}

func TestStopWaitingInDaemonQueue(t *testing.T) {
	StopPolls(t, time.Millisecond)
	a := testApp(t)
	writePrompt(t, a, "first", "")
	writePrompt(t, a, "second", "")
	release := make(chan struct{})
	defer close(release)
	hook := func(name string, staleness time.Duration) clock.Hook {
		return clock.Hook{Name: name, Trigger: occurrence.Trigger{Schedule: "20 9 * * *", Staleness: staleness}, On: true}
	}
	hooks := []clock.Hook{hook("first", time.Minute), hook("second", time.Hour)}
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.Local)
	d := &dispatch.Dispatcher{Run: func(context.Context, dispatch.Due) { <-release }, Missed: func(dispatch.Due, time.Duration) {},
		Now: func() time.Time { return now }}
	c := &clock.Clock{StatePath: filepath.Join(t.TempDir(), "state.json"), Disp: d}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tick := func() {
		if err := c.Tick(ctx, hooks, now); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	now = now.Add(80 * time.Minute)
	tick()
	done := make(chan struct{})
	go func() { stopWaiting(ctx, a, d); close(done) }()
	defer func() { cancel(); <-done }()
	_ = a.RequestStop("second", false)
	waitOutcome(t, a, "second", runstatus.OutcomeStopped)
	if _, ok := d.Drop("second", time.Now()); ok {
		t.Fatal("still queued after being stopped")
	}
}

func TestARunHoldingItsLockIsntInterrupted(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "backup", "")
	if err := runstatus.Record(a.Layout.RunStatus(), "backup", runstatus.Shown{Section: "routines", SectionTitle: "Routine", Noun: "routine", Icon: "routine"}, runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning}, time.Now()); err != nil {
		t.Fatal(err)
	}
	lock, err := filelock.Take(a.Layout.HookLock("backup"), false)
	if err != nil {
		t.Fatal(err)
	}
	a.recordInterrupted(true)
	if run := a.lastRun("backup"); run.Outcome != runstatus.OutcomeRunning {
		t.Fatalf("a run still holding its lock was marked: %+v", run)
	}
	filelock.Drop(lock)
	a.recordInterrupted(false)
	if run := a.lastRun("backup"); run.Outcome != runstatus.OutcomeFailed || !strings.Contains(run.Reason, "interrupted") {
		t.Fatalf("a run whose lock was let go: %+v", run)
	}
}
