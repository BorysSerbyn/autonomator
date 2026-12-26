package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func TestWhatTheDaemonSees(t *testing.T) {
	dir := t.TempDir()
	cfg, rd := filepath.Join(dir, "config.yaml"), filepath.Join(dir, "routines")
	_ = os.MkdirAll(rd, 0o700)
	for name, front := range map[string]string{
		"good":     "autonomator.schedule: \"20 9 * * 1-5\"\nautonomator.timeout: 30m\n",
		"badcron":  "autonomator.schedule: \"61 9 * * 1-5\"\n",
		"typo":     "autonomator.schedul: \"20 9 * * *\"\n",
		"nofolder": "autonomator.schedule: \"20 9 * * 1-5\"\nautonomator.folder: " + filepath.Join(dir, "gone") + "\n",
		"manual":   "autonomator.effort: low\n",
	} {
		writeFile(t, filepath.Join(rd, name+".prompt"), "---\n"+front+"---\nhi")
	}
	a := NewApp(LayoutOf(cfg), secrets.NewMemory())
	withGraph(a)
	for key, value := range map[string]string{"automations.good.timeout": "90m", "automations.good.effort": "high"} {
		if _, err := asked(a).SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range installed[*automation](a.graph) {
		_ = a.TrustNow(n.name)
		_, _ = asked(a).SetEnabled(Hooks, n.name, true)
	}
	writeUntrusted(t, a, "fresh", "autonomator.schedule: \"20 9 * * 1-5\"\n")
	standings, problems := map[string]occurrence.Standing{}, statusProblems(t, a)
	for _, rd := range loaded(a).assessed() {
		standings[rd.node.name] = rd.standing()
	}
	if standings["fresh"] != occurrence.Off || standings["good"] != occurrence.Ready {
		t.Fatalf("they stand %v", standings)
	}
	if problems["typo"] == "" || problems["badcron"] == "" || !strings.Contains(problems["nofolder"], "folder") ||
		!strings.Contains(problems["fresh"], "autono automations trust fresh") || len(problems) != 4 {
		t.Fatalf("problems = %v", problems)
	}
	setups := statusOf(t, a, time.Date(2026, 11, 18, 9, 0, 0, 0, time.Local))
	if s := setups["good"]; !s.Enabled || s.NextRunAt == nil || s.NextRunAt.Format("15:04") != "09:20" {
		t.Errorf("good: %+v", s)
	}
	if s := setups["manual"]; !s.Enabled || s.NextRunAt != nil {
		t.Errorf("manual-only routines have no next run: %+v", s)
	}
	if s := setups["fresh"]; s.Health != runstatus.HealthError || len(s.Problems) != 2 || !s.Problems[0].Setup || s.Problems[1].Health != runstatus.HealthAttention {
		t.Fatalf("an untrusted routine that's on is a setup problem: %+v", s)
	}
	config := func(name string) (RunConfig, LLMConfig) {
		t.Helper()
		x, _ := a.InstalledAutomation(name)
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

func TestARunWaitingWhoseFileIsDeletedIsRecordedAsNotRun(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "first", "")
	writePrompt(t, a, "second", "")
	release := make(chan struct{})
	defer close(release)
	p := pipelineOf(t, a)
	p.disp.Run = func(context.Context, dispatch.Due) error {
		<-release
		return nil
	}
	for _, name := range []string{"first", "second"} {
		p.disp.Submit(context.Background(), dispatch.Due{Occurrence: occurrence.At(name, occurrence.Manual, time.Now()), Staleness: dispatch.NeverStale})
	}
	waitOutcome(t, a, "second", runstatus.OutcomeQueued)
	if err := os.Remove(promptPath(a.Layout, "second", "Go.\n")); err != nil {
		t.Fatal(err)
	}
	synced(t, p)
	runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "second"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeStopped || !strings.Contains(runs[0].Reason, "no longer installed") {
		t.Fatalf("runs %+v", runs)
	}
}

func TestStoppingARunWaitingForItsTurn(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "first", "")
	writePrompt(t, a, "second", "")
	release := make(chan struct{})
	defer close(release)
	p := pipelineOf(t, a)
	p.disp.Run = func(context.Context, dispatch.Due) error {
		<-release
		return nil
	}
	for _, name := range []string{"first", "second"} {
		p.disp.Submit(context.Background(), dispatch.Due{Occurrence: occurrence.At(name, occurrence.Manual, time.Now()), Staleness: dispatch.NeverStale})
	}
	waitOutcome(t, a, "second", runstatus.OutcomeQueued)
	if out, err := p.stopAsked(context.Background(), "second"); err != nil || out.Outcome != runstatus.OutcomeStopped || !strings.Contains(out.Reason, "while waiting for its turn") {
		t.Fatalf("stopped: %+v %v", out, err)
	}
	if d := p.disp.Drop("second"); len(d) != 0 {
		t.Fatal("still queued after being stopped")
	}
	if _, err := p.stopAsked(context.Background(), "second"); err == nil {
		t.Fatal("stopped what isn't running")
	}
}

func TestADaemonStartingEndsTheRunsItFindsGoing(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "backup", "")
	writePrompt(t, a, "sync", "")
	recordRan(t, a, "backup", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeRunning})
	recordRan(t, a, "sync", runstatus.Run{StartedAt: time.Now(), Outcome: runstatus.OutcomeQueued})
	a.recordInterrupted()
	for name, why := range map[string]string{"backup": "during the run", "sync": "while the run waited for its turn"} {
		if run := lastRunOf(a, name); run.Outcome != runstatus.OutcomeFailed || !strings.HasSuffix(run.Reason, why) {
			t.Fatalf("%s: %+v", name, run)
		}
	}
}

func TestACommandAskingWhileTheDaemonStartsWaitsForItsAnswer(t *testing.T) {
	a := testApp(t)
	unlock, err := filelock.Lock(a.Layout.DaemonLock(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan struct{})
	close(ready)
	answering := &daemonSocket{ready: ready, daemon: &daemon{live: a.graph, judging: newJudging(a.graph, ready)}}
	time.AfterFunc(300*time.Millisecond, func() {
		if _, err := answering.listen(ctx, a.Layout.DaemonSocket()); err != nil {
			t.Error(err)
		}
	})
	if s := ok(NewClient(a.Layout).Status(ctx, StatusQuery{}))(t); s.ValidUntil == nil {
		t.Fatalf("asked while the daemon started: %+v", s)
	}
}

func TestASocketOutsideTheDataFolderIsInAFolderOnlyIOwn(t *testing.T) {
	long := LayoutOf(filepath.Join(t.TempDir(), strings.Repeat("d", socketPathMax), "config.yaml"))
	at := long.DaemonSocket()
	t.Cleanup(func() { _ = os.RemoveAll(at.private) })
	if err := os.Symlink(t.TempDir(), at.private); err != nil {
		t.Fatal(err)
	}
	if _, err := (&daemonSocket{}).listen(t.Context(), at); err == nil {
		t.Fatal("listened in a folder that's a link to another")
	}
	if _, err := at.Dial(); err == nil || !strings.Contains(err.Error(), "isn't this user's own") {
		t.Fatalf("dialled through a folder that's a link to another: %v", err)
	}
	_ = os.Remove(at.private)
	if _, err := (&daemonSocket{}).listen(t.Context(), at); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(at.private); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("its folder: %v %v", info, err)
	}
}
