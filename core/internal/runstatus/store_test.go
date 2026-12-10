package runstatus

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 18, 9, 30, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := t0.Add(d); return &t }

func TestSyncAndRecordOwnTheirFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	if s := load(t, path); s.Health != HealthNone || len(s.Routines) != 0 || s.ValidUntil != nil {
		t.Fatalf("nothing written: %+v", s)
	}
	if err := Sync(path, map[string]Setup{"standup": {Enabled: false}}, t0); err != nil {
		t.Fatal(err)
	}
	if err := Record(path, "standup", Run{StartedAt: t0, Outcome: OutcomeFailed}, t0); err != nil {
		t.Fatal(err)
	}
	s := load(t, path)
	if r := s.Routines[0]; r.Enabled || r.LastRun == nil {
		t.Fatalf("record changed setup or lost the run: %+v", r)
	}
	if s.Health != HealthNone {
		t.Fatalf("a disabled routine's failure counted: %s", s.Health)
	}
	if err := Sync(path, map[string]Setup{"standup": {Enabled: true}}, t0); err != nil {
		t.Fatal(err)
	}
	if s := load(t, path); s.Routines[0].LastRun == nil || s.Health != HealthError {
		t.Fatalf("sync dropped the last run: %+v", s)
	}
}

func TestSyncClearsFixedAndRemovedRoutines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	_ = Sync(path, map[string]Setup{"typo": {Enabled: true, Problem: "bad cron"}, "old": {Enabled: true}}, t0)
	_ = Record(path, "old", Run{StartedAt: t0, Outcome: OutcomeFailed}, t0)
	if s := load(t, path); s.Health != HealthError {
		t.Fatalf("before fix: %s", s.Health)
	}
	if err := Sync(path, map[string]Setup{"typo": {Enabled: true}}, t0); err != nil {
		t.Fatal(err)
	}
	s := load(t, path)
	if s.Health != HealthOK || len(s.Routines) != 1 || s.Routines[0].Problem != "" {
		t.Fatalf("after fix: %+v", s)
	}
}

func TestHeartbeat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	_ = Sync(path, map[string]Setup{"standup": {Enabled: true, NextRunAt: at(0)}}, t0)
	if err := Heartbeat(path, t0, time.Minute); err != nil {
		t.Fatal(err)
	}
	if s := load(t, path); !s.ValidUntil.Equal(t0.Add(time.Minute)) || s.Health != HealthOK {
		t.Fatalf("first beat: %+v", s)
	}
	_ = Record(path, "standup", Run{StartedAt: t0, Outcome: OutcomeSuccess}, t0.Add(30*time.Second))
	if s := load(t, path); !s.ValidUntil.Equal(t0.Add(time.Minute)) {
		t.Fatalf("a run extended validity: %v", s.ValidUntil)
	}
	_ = Heartbeat(path, t0.Add(5*time.Minute), time.Minute)
	if s := load(t, path); s.Health != HealthError {
		t.Fatalf("stale occurrence not caught: %s", s.Health)
	}
}

func load(t *testing.T, path string) *Status {
	t.Helper()
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSchedulerProblemAndRunningRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	_ = Sync(path, map[string]Setup{"standup": {Enabled: true}}, t0)

	_ = SetProblem(path, "config: bad yaml", t0)
	if s := load(t, path); s.Health != HealthError || s.Problem == "" {
		t.Fatalf("problem not unhealthy: %+v", s)
	}
	_ = SetProblem(path, "", t0)
	if s := load(t, path); s.Health != HealthOK || s.Problem != "" {
		t.Fatalf("problem not cleared: %+v", s)
	}

	if load(t, path).Busy {
		t.Fatal("busy with nothing running")
	}
	_ = Record(path, "standup", Run{StartedAt: t0, Outcome: OutcomeRunning}, t0)
	if s := load(t, path); s.Health != HealthOK || !s.Busy || !s.Routines[0].Running {
		t.Fatalf("a fresh run is healthy and busy: %+v", s)
	}
	_ = Heartbeat(path, t0.Add(MaxRunDuration+time.Minute), time.Minute)
	if s := load(t, path); s.Health != HealthError || s.Busy || s.Routines[0].Running {
		t.Fatalf("a run stuck past MaxRunDuration is unhealthy, not busy: %+v", s)
	}

	marked, _ := MarkInterrupted(path, t0.Add(time.Hour))
	if _, ok := marked["standup"]; !ok || len(marked) != 1 {
		t.Fatalf("marked = %v", marked)
	}
	s := load(t, path)
	if r := s.Routines[0].LastRun; r.Outcome != OutcomeFailed || !strings.Contains(r.Reason, "interrupted") || r.FinishedAt == nil {
		t.Fatalf("interrupted run: %+v", r)
	}
}

func TestQueuedAndStopped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	_ = Record(path, "a", Run{StartedAt: t0, Outcome: OutcomeStopped}, t0)
	_ = Record(path, "b", Run{StartedAt: t0, QueuedAt: &t0, Outcome: OutcomeQueued}, t0)
	if s := load(t, path); s.Health != HealthOK || s.Busy {
		t.Fatalf("a stopped run and a queued one are healthy and not busy: %+v", s)
	}
	_ = Heartbeat(path, t0.Add(3*time.Hour), time.Minute)
	if s := load(t, path); s.Health != HealthOK {
		t.Fatalf("a run queued for hours isn't stuck: %+v", s)
	}
	marked, _ := MarkInterrupted(path, t0.Add(time.Minute))
	if r, ok := marked["b"]; !ok || r.Outcome != OutcomeFailed || !strings.Contains(r.Reason, "waited for its turn") {
		t.Fatalf("a run left queued by a restart: %+v", marked)
	}
}

func TestResetHealth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	next := at(time.Hour)
	_ = Sync(path, map[string]Setup{"standup": {Enabled: true, NextRunAt: next}, "digest": {Enabled: true}}, t0)
	failed := Run{ID: "standup/1", StartedAt: t0.Add(-time.Hour), Outcome: OutcomeFailed, Reason: "no permission"}
	_ = Record(path, "standup", failed, t0)
	_ = Record(path, "digest", Run{StartedAt: t0.Add(-time.Hour), Outcome: OutcomeSuccess}, t0)
	if s := load(t, path); s.Health != HealthError {
		t.Fatalf("before: %s", s.Health)
	}
	if err := ResetHealth(path, []string{"standup", "digest", "not-here"}, t0); err != nil {
		t.Fatal(err)
	}
	_ = Sync(path, map[string]Setup{"standup": {Enabled: true, NextRunAt: next}, "digest": {Enabled: true}}, t0)
	s := load(t, path)
	if s.Health != HealthOK || len(s.Reasons) != 0 {
		t.Fatalf("a reset failure still counts: %s %+v", s.Health, s.Reasons)
	}
	for _, r := range s.Routines {
		if r.Health != HealthNone || !strings.HasPrefix(r.Summary, "Permissions changed; ") || r.HealthResetAt == nil {
			t.Errorf("%s: %s %q, want neutral", r.Name, r.Health, r.Summary)
		}
	}
	if r := s.Routines[1]; r.Name != "standup" || r.LastRun == nil || r.LastRun.ID != "standup/1" || r.LastRun.Outcome != OutcomeFailed {
		t.Fatalf("the run itself changed: %+v", r.LastRun)
	}
	_ = Record(path, "standup", Run{StartedAt: t0.Add(time.Minute), Outcome: OutcomeFailed}, t0.Add(time.Minute))
	_ = Record(path, "digest", Run{StartedAt: t0.Add(time.Minute), Outcome: OutcomeSuccess}, t0.Add(time.Minute))
	s = load(t, path)
	if s.Health != HealthError || len(s.Reasons) != 1 || s.Reasons[0].Text != "standup failed" {
		t.Fatalf("a failure since the reset: %s %+v", s.Health, s.Reasons)
	}
	if d := s.Routines[0]; d.Health != HealthOK || d.Summary != "Runs by hand" {
		t.Fatalf("a success since the reset: %s %q", d.Health, d.Summary)
	}
	_ = ResetHealth(path, []string{"standup"}, t0.Add(2*time.Minute))
	_ = Sync(path, map[string]Setup{"standup": {Enabled: true, Problem: "it needs the Input Monitoring permission"}, "digest": {Enabled: true}}, t0)
	if s = load(t, path); s.Health != HealthError || len(s.Reasons) != 1 || s.Reasons[0].Text != "standup can't be scheduled" {
		t.Fatalf("a missing permission after a reset: %s %+v", s.Health, s.Reasons)
	}
}

func TestOneReasonPerStream(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	failing := "home-key is failing: can't listen to the keyboard"
	_ = Sync(path, map[string]Setup{
		"home-joke": {Hook: true, Enabled: true, Stream: "home-key", StreamProblem: failing},
		"say-hi":    {Hook: true, Enabled: true, Stream: "home-key", StreamProblem: failing},
		"wave":      {Hook: true, Enabled: true, Stream: "home-key", StreamProblem: failing, Problem: "it isn't trusted"},
		"off":       {Hook: true, Stream: "home-key", StreamProblem: failing},
		"cal-brief": {Hook: true, Enabled: true, Stream: "cal"},
	}, t0)
	s := load(t, path)
	if s.Health != HealthError || len(s.Reasons) != 2 {
		t.Fatalf("reasons: %s %+v", s.Health, s.Reasons)
	}
	own, stream := s.Reasons[0], s.Reasons[1]
	if !own.Hook || own.Routine != "wave" || own.Text != "wave can't run" || own.Detail != "it isn't trusted" {
		t.Errorf("the hook's own reason: %+v", own)
	}
	if stream.Stream != "home-key" || stream.Routine != "" || stream.Hook ||
		stream.Text != failing+" (home-joke, say-hi and wave listen to it)" {
		t.Errorf("the stream's reason: %+v", stream)
	}
	for _, h := range s.Hooks {
		switch h.Name {
		case "home-joke", "say-hi":
			if h.Problem != "its stream "+failing || h.Health != HealthError || h.Summary != h.Name+" can't run" {
				t.Errorf("%s: %+v", h.Name, h)
			}
		case "wave":
			if h.Problem != "it isn't trusted; its stream "+failing {
				t.Errorf("%s: %q", h.Name, h.Problem)
			}
		case "cal-brief":
			if h.Health != HealthOK || h.Problem != "" || h.Stream != "cal" {
				t.Errorf("%s: %+v", h.Name, h)
			}
		}
	}
	_ = Sync(path, map[string]Setup{"home-joke": {Hook: true, Enabled: true, Stream: "home-key", StreamProblem: "home-key is paused"}}, t0)
	if s = load(t, path); len(s.Reasons) != 1 || s.Reasons[0].Text != "home-key is paused (home-joke listens to it)" {
		t.Fatalf("one hook: %+v", s.Reasons)
	}
}

func TestWaitingNotifications(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	if err := Sync(path, map[string]Setup{"a": {Enabled: true, NextRunAt: at(time.Hour)}}, t0); err != nil {
		t.Fatal(err)
	}
	set := func(w ...Waiting) *Status {
		t.Helper()
		if err := SetWaiting(path, func() ([]Waiting, error) { return w, nil }, t0); err != nil {
			t.Fatal(err)
		}
		s, _ := Load(path)
		return s
	}
	s := set(Waiting{ID: "1", Title: "Ana asked for the report"})
	if s.Health != HealthAttention || s.PendingAcknowledgements != 1 || len(s.Reasons) != 1 || !s.Reasons[0].Acknowledge ||
		s.Reasons[0].Text != "Needs acknowledgement" || s.Reasons[0].Detail != "Ana asked for the report" {
		t.Fatalf("one waiting: %+v", s)
	}
	if s := set(); s.Health != HealthOK || len(s.Reasons) != 0 || s.Waiting != nil || s.PendingAcknowledgements != 0 {
		t.Fatalf("none waiting: %+v", s)
	}
	many := make([]Waiting, WaitingShown+20)
	for i := range many {
		many[i] = Waiting{ID: fmt.Sprint(i), Title: "t"}
	}
	if s := set(many...); s.PendingAcknowledgements != len(many) || len(s.Waiting) != WaitingShown || s.Waiting[0].ID != "0" || s.Health != HealthAttention {
		t.Fatalf("more than it lists: %d, %d listed", s.PendingAcknowledgements, len(s.Waiting))
	}
}

func TestWhatNeedsTurningOnIsSetups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	if err := Sync(path, map[string]Setup{
		"pr-reviewed":   {Hook: true, Enabled: true, Problem: "it isn't trusted: its executable changed", TurnOn: true},
		"rick-gh-scout": {Hook: true, Enabled: true, Stream: "gh", StreamProblem: "gh isn't trusted (not trusted yet)", TurnOn: true},
		"digest":        {Enabled: true, Problem: "not trusted yet", TurnOn: true},
		"broken":        {Enabled: true, Problem: "its folder is missing"},
	}, t0); err != nil {
		t.Fatal(err)
	}
	if err := SetSetup(path, []string{"Turn on digest", "Turn on pr-reviewed", "Turn on rick-gh-scout"}, t0); err != nil {
		t.Fatal(err)
	}
	s, _ := Load(path)
	var texts []string
	for _, r := range s.Reasons {
		texts = append(texts, r.Text)
	}
	if len(s.Reasons) != 2 || !s.Reasons[0].Setup || s.Reasons[0].Text != "Finish Setup (3 to do)…" ||
		s.Reasons[1].Text != "broken can't be scheduled" || s.Health != HealthError {
		t.Fatalf("reasons %q", texts)
	}
	for _, h := range s.Hooks {
		if h.Health != HealthError || h.Summary != "Needs turning on" {
			t.Errorf("%s: %s %q", h.Name, h.Health, h.Summary)
		}
	}
}

func TestRed(t *testing.T) {
	s := &Status{
		Problem:   "config doesn't load",
		SetupLeft: []string{"backend"},
		Routines: []Routine{
			{Name: "ok", Enabled: true, LastRun: &Run{StartedAt: t0, Outcome: OutcomeSuccess}},
			{Name: "broken", Enabled: true, Problem: "bad cron"},
			{Name: "paused", LastRun: &Run{StartedAt: t0, Outcome: OutcomeFailed}},
			{Name: "untrusted", Enabled: true, Problem: "not trusted", TurnOn: true},
		},
		Hooks: []Routine{
			{Name: "h", Enabled: true, LastRun: &Run{ID: "r1", StartedAt: t0, Outcome: OutcomeFailed, Reason: "boom"}},
			{Name: "k1", Enabled: true, Stream: "keys", StreamProblem: "keys is failing: gone", Problem: streamPart("keys is failing: gone")},
			{Name: "k2", Enabled: true, Stream: "keys", StreamProblem: "keys is failing: gone", Problem: streamPart("keys is failing: gone")},
		},
		Remotes: []Remote{{Name: "box", State: RemoteUnreachable}},
	}
	red := s.Red(t0)
	if len(red) != 3 {
		t.Fatalf("red: %+v", red)
	}
	if why := red["routine:broken"]; why.Text != "broken can't be scheduled" || why.Detail != "bad cron" {
		t.Errorf("routine: %+v", why)
	}
	if why := red["hook:h"]; !why.Hook || why.Run != "r1" || why.Detail != "boom" {
		t.Errorf("hook: %+v", why)
	}
	if why := red["stream:keys"]; why.Stream != "keys" || !strings.Contains(why.Text, "keys is failing") {
		t.Errorf("stream: %+v", why)
	}
}

func TestGapsAreAttention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	gaps := []Gap{{Occurrence: "a", At: t0.Add(-48 * time.Hour), Outcome: OutcomeMissed, Run: "timesheet/1"}, {Occurrence: "b", At: t0.Add(-24 * time.Hour), Outcome: OutcomeFailed}}
	n, oldest := GapsOf(gaps)
	if err := Sync(path, map[string]Setup{"timesheet": {Enabled: true, Gaps: n, OldestGap: oldest}, "triage": {Enabled: true, Hook: true}}, t0); err != nil {
		t.Fatal(err)
	}
	if err := Record(path, "timesheet", Run{StartedAt: t0, Outcome: OutcomeSuccess}, t0); err != nil {
		t.Fatal(err)
	}
	s := load(t, path)
	r := s.Entry("timesheet")
	if r.Gaps != 2 || r.OldestGap.Run != "timesheet/1" || r.Health != HealthAttention || !strings.HasPrefix(r.Summary, "2 runs to catch up, the oldest ") {
		t.Fatalf("entry: %+v", r)
	}
	if s.Health != HealthAttention || len(s.Reasons) != 1 || !s.Reasons[0].Gaps || s.Reasons[0].Routine != "timesheet" || len(s.Red(t0)) != 0 {
		t.Fatalf("status: %s %+v", s.Health, s.Reasons)
	}
	if err := ResetHealth(path, []string{"timesheet"}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if s := load(t, path); s.Entry("timesheet").Health != HealthAttention {
		t.Fatalf("a health reset cleared the gaps: %+v", s.Entry("timesheet"))
	}
	if err := Record(path, "timesheet", Run{StartedAt: t0.Add(2 * time.Minute), Outcome: OutcomeFailed}, t0); err != nil {
		t.Fatal(err)
	}
	if s := load(t, path); s.Health != HealthError || len(s.Reasons) != 1 || s.Reasons[0].Gaps {
		t.Fatalf("red doesn't win: %s %+v", s.Health, s.Reasons)
	}
	if err := SetGaps(path, "triage", gaps[:1], t0); err != nil {
		t.Fatal(err)
	}
	if err := SetGaps(path, "timesheet", nil, t0); err != nil {
		t.Fatal(err)
	}
	s = load(t, path)
	if h := s.Entry("triage"); h.Health != HealthAttention || !strings.HasPrefix(h.Summary, "1 run to catch up, ") || s.Entry("timesheet").Gaps != 0 {
		t.Fatalf("SetGaps: %+v", s)
	}
}

func TestSyncKeepsANewerCatchUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	setups := map[string]Setup{"timesheet": {Enabled: true}}
	if err := Sync(path, setups, t0); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		started time.Time
		kept    bool
	}{{t0.Add(time.Second), true}, {t0.Add(-time.Second), false}} {
		if err := SetCatchingUp(path, "timesheet", &CatchingUp{StartedAt: c.started}, t0); err != nil {
			t.Fatal(err)
		}
		if err := Sync(path, setups, t0); err != nil {
			t.Fatal(err)
		}
		if got := load(t, path).Entry("timesheet").CatchingUp != nil; got != c.kept {
			t.Fatalf("started %s: kept %v", c.started, got)
		}
	}
}

func TestALongRunIsStuckOnlyPastItsOwnDeadline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	_ = Record(path, "sweep", Run{StartedAt: t0, Outcome: OutcomeRunning, Deadline: at(MaxRunDuration + time.Hour)}, t0)
	_ = Heartbeat(path, t0.Add(MaxRunDuration+time.Minute), time.Minute)
	if s := load(t, path); s.Health != HealthOK || !s.Busy {
		t.Fatalf("within its own timeout: %+v", s)
	}
	_ = Heartbeat(path, t0.Add(MaxRunDuration+time.Hour+StuckGrace+time.Minute), time.Minute)
	if s := load(t, path); s.Health != HealthError || s.Busy {
		t.Fatalf("past its deadline: %+v", s)
	}
}
