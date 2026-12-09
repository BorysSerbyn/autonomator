package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func TestStatusSetups(t *testing.T) {
	a := testApp(t)
	now := time.Date(2026, 11, 18, 9, 0, 0, 0, time.Local)
	for name, front := range map[string]string{
		"standup": "autonomator.schedule: \"20 9 * * 1-5\"\n",
		"off":     "autonomator.schedule: \"20 9 * * 1-5\"\n",
		"manual":  "description: by hand\n",
	} {
		x := writeGapsRoutine(t, a, name, front)
		if err := a.Trust(x); err != nil {
			t.Fatal(err)
		}
		if err := a.SetEnabled(x, name != "off"); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(a.Layout.Routines(), "typo.prompt"), []byte("---\nautonomator.schedul: \"20 9 * * *\"\n---\nhi"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := a.plan(nil, now)
	if err != nil {
		t.Fatal(err)
	}
	setups := p.setups

	if s := setups["standup"]; !s.Enabled || s.NextRunAt == nil || s.NextRunAt.Format("15:04") != "09:20" {
		t.Errorf("standup: %+v", s)
	}
	if s := setups["off"]; s.Enabled || s.NextRunAt != nil {
		t.Errorf("disabled routines have no next run: %+v", s)
	}
	if s := setups["manual"]; !s.Enabled || s.NextRunAt != nil {
		t.Errorf("manual-only routines have no next run: %+v", s)
	}
	if s := setups["typo"]; !s.Enabled || s.Problem == "" {
		t.Errorf("broken routines are enabled with their problem: %+v", s)
	}
}

func TestScheduledJobsReportsProblems(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(cfg, "settings:\n  routines.badcron.schedule: \"61 9 * * *\"\n")
	rd := filepath.Join(dir, "routines")
	write(filepath.Join(rd, "good.prompt"), "---\nautonomator.schedule: \"20 9 * * 1-5\"\n---\nhi")
	write(filepath.Join(rd, "badcron.prompt"), "---\nautonomator.schedule: \"20 9 * * 1-5\"\n---\nhi")
	write(filepath.Join(rd, "typo.prompt"), "---\nautonomator.schedul: \"20 9 * * *\"\n---\nhi")
	// Enabled and scheduled, but its folder is gone: every run would fail.
	write(filepath.Join(rd, "nofolder.prompt"), "---\nautonomator.schedule: \"20 9 * * 1-5\"\nautonomator.folder: "+filepath.Join(dir, "gone")+"\n---\nhi")

	a, err := load(cfg, nil, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	// Made after trust was first used: enabled, but not trusted yet.
	if err := a.InitTrust(); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(rd, "fresh.prompt"), "---\nautonomator.schedule: \"20 9 * * 1-5\"\n---\nhi")
	jobs, problems, err := scheduledJobs(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 || jobs[0].Name != "fresh" || jobs[0].Enabled || jobs[1].Name != "good" || !jobs[1].Enabled {
		t.Fatalf("jobs = %+v", jobs)
	}
	if problems["typo"] == "" || problems["badcron"] == "" || !strings.Contains(problems["nofolder"], "folder") ||
		!strings.Contains(problems["fresh"], "routines trust fresh") || len(problems) != 4 {
		t.Fatalf("problems = %v", problems)
	}
	// The one that only isn't trusted is setup's to turn on, no reason of
	// its own; the one missing its folder stays one.
	setups := planSetups(t, a)
	if !setups["fresh"].TurnOn || setups["nofolder"].TurnOn || setups["typo"].TurnOn {
		t.Fatalf("turn on: fresh %v, nofolder %v, typo %v", setups["fresh"].TurnOn, setups["nofolder"].TurnOn, setups["typo"].TurnOn)
	}
}

func TestRunOutcomeMapsEveryError(t *testing.T) {
	t0 := time.Date(2026, 11, 19, 9, 20, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		res    *RunResult
		err    error
		want   runstatus.Outcome
		reason string
	}{
		"done":            {res: &RunResult{Agent: &llm.Result{Outcome: llm.OutcomeDone}}, want: runstatus.OutcomeSuccess},
		"nothing to do":   {res: &RunResult{Note: "nothing to do: already posted"}, want: runstatus.OutcomeSuccess, reason: "nothing to do: already posted"},
		"routine failed":  {err: &llm.RoutineFailedError{Reason: "send_message failed: refused"}, want: runstatus.OutcomeFailed, reason: "send_message failed: refused"},
		"backend error":   {err: errors.New("claude: max turns"), want: runstatus.OutcomeFailed, reason: "claude: max turns"},
		"sign-in expired": {err: &mcp.NeedsReauthError{Server: "chat"}, want: runstatus.OutcomeNeedsReauth},
	} {
		got := runOutcome(t0, t0.Add(time.Minute), tc.res, tc.err)
		if got.Outcome != tc.want || (tc.reason != "" && got.Reason != tc.reason) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestEffectiveConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(cfg, []byte("settings:\n  routines.sweep.timeout: 90m\n  routines.sweep.effort: high\n"), 0o600)
	rd := filepath.Join(dir, "routines")
	_ = os.MkdirAll(rd, 0o700)
	_ = os.WriteFile(filepath.Join(rd, "sweep.prompt"), []byte("---\nautonomator.schedule: \"0 9 * * 1\"\nautonomator.timeout: 30m\n---\nhi"), 0o600)
	_ = os.WriteFile(filepath.Join(rd, "adhoc.prompt"), []byte("---\nautonomator.effort: low\n---\nhi"), 0o600)
	a, err := load(cfg, nil, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	config := func(name string) (RunConfig, RoutineConfig) {
		t.Helper()
		x, err := a.Find(name)
		if err != nil {
			t.Fatal(err)
		}
		c, err := a.RunConfig(x)
		if err != nil {
			t.Fatal(err)
		}
		rc, err := a.RoutineConfig(*x.Prompt())
		if err != nil {
			t.Fatal(err)
		}
		return c, rc
	}
	if c, rc := config("sweep"); !c.Enabled || c.Schedule != "0 9 * * 1" || c.Staleness != time.Hour || c.Timeout != 90*time.Minute || rc.Effort != "high" {
		t.Fatalf("settings override the file, defaults fill the rest: %+v %+v", c, rc)
	}
	if c, rc := config("adhoc"); c.Schedule != "" || c.Timeout != 20*time.Minute || rc.Effort != "low" {
		t.Fatalf("manual-only routine: %+v %+v", c, rc)
	}
}

func backendNamed(a *App, name string) llm.Backend {
	b, _ := registry.Get(name, a.LLMEnv())
	return b
}

func TestBackendModelMapping(t *testing.T) {
	a := testApp(t)
	for name, want := range map[string]string{"api": "claude-haiku-5-5", "claude-code": "claude-haiku-5-5", "codex": ""} {
		if name == "codex" {
			if _, err := backendNamed(a, name).AgentModel("anthropic/claude-haiku-5-5"); err == nil {
				t.Error("codex took a Claude model")
			}
			continue
		}
		got, err := backendNamed(a, name).AgentModel("anthropic/claude-haiku-5-5")
		if err != nil || got != want {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if got, err := backendNamed(a, "codex").AgentModel("openai/gpt-5.5"); err != nil || got != "gpt-5.5" {
		t.Errorf("codex: %q %v", got, err)
	}
	if got, _ := backendNamed(a, "claude-code").AgentModel(""); got != "" {
		t.Errorf("no model means the CLI's default, got %q", got)
	}
}

// A run still waiting in the daemon's queue is stopped by a stop request.
func TestStopWaitingInDaemonQueue(t *testing.T) {
	a := testApp(t)
	release := make(chan struct{})
	defer close(release)
	job := func(name string, staleness time.Duration) scheduler.Job {
		return scheduler.Job{Name: name, Schedule: "20 9 * * *", Staleness: staleness, Enabled: true}
	}
	now := time.Date(2026, 11, 18, 8, 0, 0, 0, time.Local)
	d := &dispatch.Dispatcher{Run: func(context.Context, dispatch.Due) { <-release }, Missed: func(dispatch.Due, time.Duration) {},
		Now: func() time.Time { return now }}
	s := &scheduler.Scheduler{
		StatePath: filepath.Join(t.TempDir(), "state.json"),
		Jobs: func() ([]scheduler.Job, error) {
			return []scheduler.Job{job("first", time.Minute), job("second", time.Hour)}, nil
		},
		Dispatcher: d,
		Now:        func() time.Time { return now },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = s.Tick(ctx)
	now = now.Add(80 * time.Minute) // 09:20: first runs, second waits in the queue
	_ = s.Tick(ctx)
	done := make(chan struct{})
	go func() { stopWaiting(ctx, a, d); close(done) }()
	// It records the run (status, then history) after the status shows:
	// wait for it before the test's folders go.
	defer func() { cancel(); <-done }()
	_ = a.RequestStop("second", false)
	waitOutcome(t, a, "second", runstatus.OutcomeStopped)
	if _, ok := d.Drop("second"); ok {
		t.Fatal("still queued after being stopped")
	}
}

// The scheduler runs programs too, outside the run queue; an untrusted one
// isn't scheduled, saying why.
func TestScheduledJobsHavePrograms(t *testing.T) {
	a := testApp(t)
	if err := a.InitTrust(); err != nil {
		t.Fatal(err)
	}
	add := func(name string) {
		t.Helper()
		src := t.TempDir()
		prog := "prog"
		if runtime.GOOS == "windows" {
			prog = "prog.cmd"
		}
		_ = os.WriteFile(filepath.Join(src, prog), []byte("#!/bin/sh\ntrue\n"), 0o755)
		desc := filepath.Join(src, programs.DescriptionFile)
		_ = os.WriteFile(desc, []byte("executable: ./"+prog+"\nwrites: false\nschedule: \"0 9 * * *\"\n"), 0o600)
		if _, err := programs.In(a.Layout.Programs()).Add(name, desc, false); err != nil {
			t.Fatal(err)
		}
	}
	add("trusted")
	add("fresh")
	x, err := a.Find("trusted")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	jobs, problems, err := scheduledJobs(a)
	if err != nil {
		t.Fatal(err)
	}
	jobs = slices.DeleteFunc(jobs, func(j scheduler.Job) bool { return !j.Enabled })
	if len(jobs) != 1 || jobs[0].Name != "trusted" || !jobs[0].Parallel || jobs[0].Schedule != "0 9 * * *" {
		t.Fatalf("jobs = %+v", jobs)
	}
	if !strings.Contains(problems["fresh"], "not trusted yet") {
		t.Fatalf("problems = %v", problems)
	}
}

// A run keeps the ID it was given: one recorded before IDs had nanoseconds
// (interrupted at startup) is saved, and notified, under that ID.
func TestRecordRunKeepsItsID(t *testing.T) {
	a := testApp(t)
	started := time.Date(2026, 11, 19, 9, 20, 22, 123, time.UTC)
	old := runstatus.Run{ID: "r/2026-11-19T092022", StartedAt: started, Outcome: runstatus.OutcomeFailed, Reason: "interrupted"}
	notifyTurnedRed(a, time.Now())
	record(a, "r", occurrence.New(occurrence.Schedule, started), old)
	if _, err := history.Get(a.Layout.History(), old.ID); err != nil {
		t.Fatalf("not saved under its ID: %v", err)
	}
	record(a, "r", occurrence.New(occurrence.Schedule, started), runstatus.Run{StartedAt: started, Outcome: runstatus.OutcomeFailed, Reason: "again"})
	s, _ := runstatus.Load(a.Layout.RunStatus())
	id := s.LastRun("r").ID
	if e, err := history.Get(a.Layout.History(), id); err != nil || e.Reason != "again" || id == old.ID {
		t.Fatalf("a new one: %s %v", id, err)
	}
	f, _ := notifications.Load(a.Layout.Notifications())
	if len(f.Notifications) != 1 || f.Notifications[0].Run != old.ID {
		t.Fatalf("%+v", f.Notifications)
	}
}

func scheduledJobs(a *App) ([]scheduler.Job, map[string]string, error) {
	p, err := a.plan(nil, time.Now())
	if err != nil {
		return nil, nil, err
	}
	problems := map[string]string{}
	for name, s := range p.setups {
		if s.Problem != "" && !s.Hook {
			problems[name] = s.Problem
		}
	}
	return p.jobs, problems, nil
}

func planSetups(t *testing.T, a *App) map[string]runstatus.Setup {
	t.Helper()
	p, err := a.plan(nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return p.setups
}
