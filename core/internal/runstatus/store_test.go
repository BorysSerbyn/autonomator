package runstatus

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

var t0 = time.Date(2026, 11, 18, 9, 30, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := t0.Add(d); return &t }

func TestHeartbeat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	_ = Sync(path, map[string]Setup{"standup": {Entry: Entry{Enabled: true, NextRunAt: at(0)}}}, t0)
	if err := Heartbeat(path, t0, time.Minute); err != nil {
		t.Fatal(err)
	}
	if s := load(t, path); !s.ValidUntil.Equal(t0.Add(time.Minute)) || s.Health != HealthOK {
		t.Fatalf("first beat: %+v", s)
	}
	_ = Record(path, "standup", Shown{Section: "routines"}, Run{StartedAt: t0, Outcome: OutcomeSuccess}, t0.Add(30*time.Second))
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

func TestQueuedAndStopped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	_ = Record(path, "a", Shown{Section: "routines"}, Run{StartedAt: t0, Outcome: OutcomeStopped}, t0)
	_ = Record(path, "b", Shown{Section: "routines"}, Run{StartedAt: t0, QueuedAt: &t0, Outcome: OutcomeQueued}, t0)
	if s := load(t, path); s.Health != HealthOK || s.Busy {
		t.Fatalf("a stopped run and a queued one are healthy and not busy: %+v", s)
	}
	_ = Heartbeat(path, t0.Add(3*time.Hour), time.Minute)
	if s := load(t, path); s.Health != HealthOK {
		t.Fatalf("a run queued for hours isn't stuck: %+v", s)
	}
	marked, _ := MarkInterrupted(path, t0.Add(time.Minute), func(string, Run) bool { return true })
	if r, ok := marked["b"]; !ok || r.Outcome != OutcomeFailed || r.ReasonSays.Kind != "interrupted-waiting" {
		t.Fatalf("a run left queued by a restart: %+v", marked)
	}
}

func TestRed(t *testing.T) {
	s := &Status{
		Problem:   "config doesn't load",
		SetupLeft: []string{"backend"},
		Entries: []Entry{
			{Name: "ok", Enabled: true, LastRun: &Run{StartedAt: t0, Outcome: OutcomeSuccess}},
			{Name: "broken", Enabled: true, Problems: []Problem{{Text: "bad cron"}}},
			{Name: "paused", LastRun: &Run{StartedAt: t0, Outcome: OutcomeFailed}},
			{Name: "untrusted", Enabled: true, Problems: []Problem{{Text: "not trusted"}}, TurnOn: true},
			{Name: "h", Enabled: true, LastRun: &Run{ID: "r1", StartedAt: t0, Outcome: OutcomeFailed, Reason: "boom"}},
			{Name: "k1", Enabled: true, Stream: "keys", Problems: []Problem{{Text: "keys is failing: gone", Stream: "keys"}}},
			{Name: "k2", Enabled: true, Stream: "keys", Problems: []Problem{{Text: "keys is failing: gone", Stream: "keys"}}},
		},
		Remotes: []Remote{{Name: "box", State: RemoteUnreachable}},
	}
	red := s.Red(t0)
	if len(red) != 3 {
		t.Fatalf("red: %+v", red)
	}
	if why := red["routine:broken"]; why.Says.String() != "cant-run broken" || why.DetailSays.String() != "problems (text bad cron)" {
		t.Errorf("routine: %+v", why)
	}
	if why := red["routine:h"]; why.Run != "r1" || why.Detail != "boom" {
		t.Errorf("hook: %+v", why)
	}
	if why := red["stream:keys"]; why.Stream != "keys" || !strings.Contains(why.Says.String(), "keys is failing") {
		t.Errorf("stream: %+v", why)
	}
}

func TestALongRunIsStuckOnlyPastItsOwnDeadline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	_ = Record(path, "sweep", Shown{Section: "routines"}, Run{StartedAt: t0, Outcome: OutcomeRunning, Deadline: at(MaxRunDuration + time.Hour)}, t0)
	_ = Heartbeat(path, t0.Add(MaxRunDuration+time.Minute), time.Minute)
	if s := load(t, path); s.Health != HealthOK || !s.Busy {
		t.Fatalf("within its own timeout: %+v", s)
	}
	_ = Heartbeat(path, t0.Add(MaxRunDuration+time.Hour+StuckGrace+time.Minute), time.Minute)
	if s := load(t, path); s.Health != HealthError || s.Busy {
		t.Fatalf("past its deadline: %+v", s)
	}
}

func TestSyncKeepsANewerCatchUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	setups := map[string]Setup{"timesheet": {Entry: Entry{Enabled: true}}}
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

func TestOneReasonPerStream(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	failing := "home-key is failing: can't listen to the keyboard"
	_ = Sync(path, map[string]Setup{
		"home-joke": {Entry: Entry{Enabled: true, Stream: "home-key", Problems: []Problem{{Text: failing, Stream: "home-key"}}}},
		"say-hi":    {Entry: Entry{Enabled: true, Stream: "home-key", Problems: []Problem{{Text: failing, Stream: "home-key"}}}},
		"wave":      {Entry: Entry{Enabled: true, Stream: "home-key", Problems: []Problem{{Text: "it isn't trusted"}, {Text: failing, Stream: "home-key"}}}},
		"off":       {Entry: Entry{Stream: "home-key", Problems: []Problem{{Text: failing, Stream: "home-key"}}}},
		"cal-brief": {Entry: Entry{Enabled: true, Stream: "cal"}},
	}, t0)
	s := load(t, path)
	if s.Health != HealthError || len(s.Reasons) != 2 {
		t.Fatalf("reasons: %s %+v", s.Health, s.Reasons)
	}
	own, stream := s.Reasons[0], s.Reasons[1]
	if own.Hook != "wave" || own.Says.String() != "cant-run wave" || own.DetailSays.String() != "problems (text it isn't trusted)" {
		t.Errorf("the hook's own reason: %+v", own)
	}
	if stream.Stream != "home-key" || stream.Hook != "" ||
		stream.Says.String() != "stream-failing (text "+failing+") (listeners home-joke say-hi wave)" {
		t.Errorf("the stream's reason: %+v", stream)
	}
	for _, h := range s.Entries {
		switch h.Name {
		case "home-joke", "say-hi":
			if len(h.Problems) != 1 || h.Problems[0].Stream != "home-key" || h.Health != HealthError || h.SummarySays.String() != "cant-run "+h.Name {
				t.Errorf("%s: %+v", h.Name, h)
			}
		case "wave":
			if len(h.Problems) != 2 || h.Problems[0].Text != "it isn't trusted" || h.Problems[1].Text != failing {
				t.Errorf("%s: %+v", h.Name, h.Problems)
			}
		case "cal-brief":
			if h.Health != HealthOK || len(h.Problems) != 0 || h.Stream != "cal" {
				t.Errorf("%s: %+v", h.Name, h)
			}
		}
	}
	_ = Sync(path, map[string]Setup{"home-joke": {Entry: Entry{Enabled: true, Stream: "home-key", Problems: []Problem{{Text: "home-key is paused", Stream: "home-key"}}}}}, t0)
	if s = load(t, path); len(s.Reasons) != 1 || s.Reasons[0].Says.String() != "stream-failing (text home-key is paused) (listeners home-joke)" {
		t.Fatalf("one hook: %+v", s.Reasons)
	}
}

func TestWaitingNotifications(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	if err := Sync(path, map[string]Setup{"a": {Entry: Entry{Enabled: true, NextRunAt: at(time.Hour)}}}, t0); err != nil {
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
	if s.Health != HealthAttention || s.PendingAcknowledgements != 1 || len(s.Reasons) != 1 || s.Reasons[0].Action != "show-notifications" ||
		s.Reasons[0].Says.Kind != "needs-acknowledgement" || s.Reasons[0].Detail != "Ana asked for the report" {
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
		"pr-reviewed":   {Entry: Entry{Enabled: true, Problems: []Problem{{Text: "it isn't trusted: its executable changed"}}, TurnOn: true}},
		"rick-gh-scout": {Entry: Entry{Enabled: true, Stream: "gh", Problems: []Problem{{Text: "gh isn't trusted (not trusted yet)", Stream: "gh"}}, TurnOn: true}},
		"digest":        {Entry: Entry{Enabled: true, Problems: []Problem{{Text: "not trusted yet"}}, TurnOn: true}},
		"broken":        {Entry: Entry{Enabled: true, Problems: []Problem{{Text: "its folder is missing"}}}},
	}, t0); err != nil {
		t.Fatal(err)
	}
	if err := SetSetup(path, []string{"Turn on digest", "Turn on pr-reviewed", "Turn on rick-gh-scout"}, t0); err != nil {
		t.Fatal(err)
	}
	s, _ := Load(path)
	var texts []string
	for _, r := range s.Reasons {
		texts = append(texts, r.Says.String())
	}
	if len(s.Reasons) != 2 || s.Reasons[0].Action != "show-setup" || s.Reasons[0].Says.String() != "finish-setup 3" ||
		s.Reasons[1].Says.String() != "cant-run broken" || s.Health != HealthError {
		t.Fatalf("reasons %q", texts)
	}
	for _, h := range s.Entries {
		if h.Name != "broken" && (h.Health != HealthError || h.SummarySays.Kind != "needs-turning-on") {
			t.Errorf("%s: %s %q", h.Name, h.Health, h.Summary)
		}
	}
}

func TestSchedulerProblemAndRunningRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-status.json")
	_ = Sync(path, map[string]Setup{"standup": {Entry: Entry{Enabled: true}}}, t0)

	_ = SetProblem(path, said.So("text", "config: bad yaml"), t0)
	if s := load(t, path); s.Health != HealthError || s.ProblemSays.IsZero() {
		t.Fatalf("problem not unhealthy: %+v", s)
	}
	_ = SetProblem(path, said.Text{}, t0)
	if s := load(t, path); s.Health != HealthOK || !s.ProblemSays.IsZero() {
		t.Fatalf("problem not cleared: %+v", s)
	}

	if load(t, path).Busy {
		t.Fatal("busy with nothing running")
	}
	_ = Record(path, "standup", Shown{Section: "routines"}, Run{StartedAt: t0, Outcome: OutcomeRunning}, t0)
	if s := load(t, path); s.Health != HealthOK || !s.Busy || !s.Entries[0].Running {
		t.Fatalf("a fresh run is healthy and busy: %+v", s)
	}
	_ = Heartbeat(path, t0.Add(MaxRunDuration+time.Minute), time.Minute)
	if s := load(t, path); s.Health != HealthError || s.Busy || s.Entries[0].Running {
		t.Fatalf("a run stuck past MaxRunDuration is unhealthy, not busy: %+v", s)
	}

	marked, _ := MarkInterrupted(path, t0.Add(time.Hour), func(string, Run) bool { return true })
	if _, ok := marked["standup"]; !ok || len(marked) != 1 {
		t.Fatalf("marked = %v", marked)
	}
	s := load(t, path)
	if r := s.Entries[0].LastRun; r.Outcome != OutcomeFailed || r.ReasonSays.Kind != "interrupted" || r.FinishedAt == nil {
		t.Fatalf("interrupted run: %+v", r)
	}
}
