package clock

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type job struct {
	Name        string
	Schedule    occurrence.Schedule
	Staleness   time.Duration
	Enabled     bool
	Parallel    bool
	Window      time.Duration
	StandsAlone bool
}

func (j job) hook() Hook {
	h := Hook{Name: j.Name, Trigger: occurrence.Trigger{Schedule: j.Schedule, Staleness: j.Staleness}, On: j.Enabled, Parallel: j.Parallel}
	if j.StandsAlone {
		h.Keep = j.Window
	}
	return h
}

type harness struct {
	st       State
	marks    map[string]Marks
	mu       sync.Mutex
	newest   map[string]runstatus.Run
	cameDue  func(hook string, at []time.Time)
	d        *dispatch.Dispatcher
	run      func(ctx context.Context, name string, o occurrence.Actual, queuedAt *time.Time)
	queued   func(name string, o occurrence.Actual, at time.Time)
	now      time.Time
	jobs     []job
	events   []string
	runTakes time.Duration
}

func newHarness(t *testing.T, now string) *harness {
	h := &harness{now: at(t, now), marks: map[string]Marks{}, newest: map[string]runstatus.Run{}}
	h.run = func(_ context.Context, name string, o occurrence.Actual, _ *time.Time) {
		h.events = append(h.events, "run "+name+" "+o.At().Format("Mon 15:04"))
		h.now = h.now.Add(h.runTakes)
	}
	h.d = &dispatch.Dispatcher{
		Run: func(ctx context.Context, d dispatch.Due) error {
			h.mu.Lock()
			run := runstatus.Run{StartedAt: h.now, For: new(d.Occurrence.At())}
			h.mu.Unlock()
			h.run(ctx, d.Hook(), d.Occurrence, d.QueuedAt)
			h.mu.Lock()
			run.FinishedAt = new(h.now)
			h.newest[d.Hook()] = run
			h.mu.Unlock()
			return nil
		},
		Missed: func(d dispatch.Due, _ time.Duration) {
			h.events = append(h.events, "missed "+d.Hook()+" "+d.Occurrence.At().Format("Mon 15:04"))
		},
		Queued: func(d dispatch.Due) {
			if h.queued != nil {
				h.queued(d.Hook(), d.Occurrence, *d.QueuedAt)
			}
		},
		Now: func() time.Time { return h.now },
	}
	return h
}

func (h *harness) Tick() error {
	var hooks []Hook
	for _, j := range h.jobs {
		hooks = append(hooks, j.hook())
	}
	h.ticking(hooks)
	return nil
}

func (h *harness) ticking(hooks []Hook) {
	h.mu.Lock()
	for i := range hooks {
		hooks[i].Marks, hooks[i].Busy = h.marks[hooks[i].Name], h.d.Busy(hooks[i].Name)
		if run, ok := h.newest[hooks[i].Name]; ok {
			hooks[i].Newest = &run
		}
	}
	h.mu.Unlock()
	t := Ticked(h.st, hooks, h.now)
	h.st = t.State
	for name, m := range h.marks {
		h.marks[name] = m.Unexpected()
	}
	for name, m := range t.Marks {
		h.marks[name] = m
	}
	for _, hook := range hooks {
		if at := t.CameDue[hook.Name]; len(at) > 0 && h.cameDue != nil {
			h.cameDue(hook.Name, at)
		}
	}
	for _, m := range t.Missed {
		h.d.Missed(m.Due, m.Late)
	}
	h.d.SubmitAll(context.Background(), t.Due)
}

func at(t *testing.T, s string) time.Time {
	v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (h *harness) tick(t *testing.T, now string) string {
	t.Helper()
	h.now = at(t, now)
	h.events = nil
	if err := h.Tick(); err != nil {
		t.Fatal(err)
	}
	h.d.Wait()
	return strings.Join(h.events, "; ")
}

var (
	standup = job{Name: "standup", Schedule: "20 9 * * 1-5", Staleness: 10 * time.Minute, Enabled: true}
	digest  = job{Name: "digest", Schedule: "20 9 * * 1-5", Staleness: 12 * time.Hour, Enabled: true}
)

func TestRunsOnceAtItsTime(t *testing.T) {
	h := newHarness(t, "2026-11-18 09:00")
	h.jobs = []job{standup}
	if got := h.tick(t, "2026-11-18 09:00"); got != "" {
		t.Fatalf("before occurrence: %q", got)
	}
	if got := h.tick(t, "2026-11-18 09:20"); got != "run standup Wed 09:20" {
		t.Fatalf("at occurrence: %q", got)
	}
	if got := h.tick(t, "2026-11-18 09:21"); got != "" {
		t.Fatalf("ran twice: %q", got)
	}
}

func TestCatchUpWithinStalenessElseMissed(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	h.jobs = []job{standup, digest}
	h.tick(t, "2026-11-18 08:00")
	if got := h.tick(t, "2026-11-18 09:45"); got != "missed standup Wed 09:20; run digest Wed 09:20" {
		t.Fatalf("got %q", got)
	}
}

func TestSoonestStaleFirstAndRecheck(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	h.jobs = []job{digest, standup}
	h.tick(t, "2026-11-18 08:00")
	if got := h.tick(t, "2026-11-18 09:20"); got != "run standup Wed 09:20; run digest Wed 09:20" {
		t.Fatalf("order: %q", got)
	}

	h2 := newHarness(t, "2026-11-18 08:00")
	slow := job{Name: "a-slow", Schedule: "20 9 * * 1-5", Staleness: 5 * time.Minute, Enabled: true}
	h2.jobs = []job{slow, standup}
	h2.runTakes = 12 * time.Minute
	h2.tick(t, "2026-11-18 08:00")
	if got := h2.tick(t, "2026-11-18 09:20"); got != "run a-slow Wed 09:20; missed standup Wed 09:20" {
		t.Fatalf("recheck: %q", got)
	}
}

func TestFirstStartAndLongOutage(t *testing.T) {
	h := newHarness(t, "2026-11-18 09:22")
	h.jobs = []job{standup}
	if got := h.tick(t, "2026-11-18 09:22"); got != "run standup Wed 09:20" {
		t.Fatalf("first start in window: %q", got)
	}
	h = newHarness(t, "2026-11-18 11:00")
	h.jobs = []job{standup}
	if got := h.tick(t, "2026-11-18 11:00"); got != "" {
		t.Fatalf("first start late: %q", got)
	}
	if got := h.tick(t, "2026-11-23 09:25"); got != "run standup Mon 09:20" {
		t.Fatalf("after outage: %q", got)
	}
}

func TestEveryOccurrenceItPassesIsTold(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	alone := standup
	alone.StandsAlone, alone.Window = true, 14*24*time.Hour
	h.jobs = []job{alone, digest}
	var told []string
	h.cameDue = func(hook string, at []time.Time) {
		for _, t := range at {
			told = append(told, hook+" "+t.Format("Mon 15:04"))
		}
	}
	h.tick(t, "2026-11-18 08:00")
	if got := h.tick(t, "2026-11-20 09:21"); got != "run standup Fri 09:20; run digest Fri 09:20" || strings.Join(told, ", ") != "standup Fri 09:20, standup Thu 09:20, standup Wed 09:20" {
		t.Fatalf("got %q, told %v", got, told)
	}
}

func TestWhatCameDueBeforeItWasTurnedOffIsTold(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	alone := standup
	alone.StandsAlone, alone.Window = true, 14*24*time.Hour
	h.jobs = []job{alone}
	var told []string
	h.cameDue = func(_ string, at []time.Time) {
		for _, t := range at {
			told = append(told, t.Format("Mon 15:04"))
		}
	}
	h.tick(t, "2026-11-18 08:00")
	alone.Enabled = false
	h.jobs = []job{alone}
	h.tick(t, "2026-11-19 10:00")
	h.tick(t, "2026-11-20 10:00")
	if got := strings.Join(told, ", "); got != "Thu 09:20, Wed 09:20" {
		t.Fatalf("told %q", got)
	}
}

func TestDisabledBuildsNoBacklog(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	off := standup
	off.Enabled = false
	h.jobs = []job{off}
	if got := h.tick(t, "2026-11-18 09:20"); got != "" {
		t.Fatalf("disabled ran: %q", got)
	}
	h.jobs = []job{standup}
	if got := h.tick(t, "2026-11-18 09:22"); got != "" {
		t.Fatalf("re-enabled ran an occurrence from while disabled: %q", got)
	}
}

func TestBusyRoutinesOccurrenceWaits(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	every := job{Name: "p", Schedule: "*/10 * * * *", Staleness: 15 * time.Minute, Enabled: true, Parallel: true}
	h.jobs = []job{every}
	h.tick(t, "2026-11-18 08:00")
	release := make(chan struct{})
	var runs []string
	var mu sync.Mutex
	h.run = func(_ context.Context, _ string, o occurrence.Actual, _ *time.Time) {
		mu.Lock()
		runs = append(runs, o.At().Format("15:04"))
		mu.Unlock()
		<-release
	}
	h.now = at(t, "2026-11-18 08:10")
	_ = h.Tick()
	h.now = at(t, "2026-11-18 08:20")
	_ = h.Tick()
	h.now = at(t, "2026-11-18 08:30")
	_ = h.Tick()
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if len(runs) != 1 {
		t.Fatalf("overlapped itself: %v", runs)
	}
	mu.Unlock()
	close(release)
	h.d.Wait()
	if got := h.tick(t, "2026-11-18 08:32"); got != "" || len(runs) != 2 || runs[1] != "08:30" {
		t.Fatalf("waiting occurrence: %q %v", got, runs)
	}
}

func TestOccurrencesWhileOn(t *testing.T) {
	daily := job{Name: "sheet", Schedule: "0 9 * * *", Staleness: time.Hour, Enabled: false, Window: 14 * 24 * time.Hour, StandsAlone: true}
	h := newHarness(t, "2026-11-16 08:00")
	h.jobs = []job{daily}
	occurrences := func(now string) string {
		t.Helper()
		on := h.marks["sheet"].Listening
		if on == nil {
			return "false <nil>"
		}
		var got []string
		for o := range on.Replay("sheet", at(t, now)) {
			got = append([]string{o.At().Format("Mon")}, got...)
		}
		return strings.Join(got, " ")
	}
	h.tick(t, "2026-11-16 08:00")
	if got := occurrences("2026-11-16 08:00"); got != "false <nil>" {
		t.Fatalf("never turned on: %q", got)
	}
	daily.Enabled = true
	h.jobs = []job{daily}
	h.tick(t, "2026-11-16 09:30")
	paused := daily
	paused.Enabled = false
	h.jobs = []job{paused}
	h.tick(t, "2026-11-17 08:00")
	h.jobs = []job{daily}
	h.tick(t, "2026-11-19 08:00")
	if got := occurrences("2026-11-20 10:00"); got != "Thu Fri" {
		t.Fatalf("occurrences: %q", got)
	}
	daily.Schedule = "0 10 * * *"
	h.jobs = []job{daily}
	h.tick(t, "2026-11-21 12:00")
	if got := occurrences("2026-11-22 12:00"); got != "Sun" {
		t.Fatalf("after a schedule change: %q", got)
	}
	daily.StandsAlone = false
	h.jobs = []job{daily}
	h.tick(t, "2026-11-23 12:00")
	if got := occurrences("2026-11-23 12:00"); got != "false <nil>" {
		t.Fatalf("superseding: %q", got)
	}
	daily.StandsAlone = true
	h.jobs = []job{daily}
	h.tick(t, "2026-11-24 09:30")
	if got := occurrences("2026-11-25 12:00"); got != "Tue Wed" {
		t.Fatalf("standing alone again: %q", got)
	}
}

func TestARestartMidRunDoesntRunItAgain(t *testing.T) {
	h := newHarness(t, "2026-11-18 09:00")
	h.jobs = []job{standup}
	h.tick(t, "2026-11-18 09:00")
	var again []string
	h.run = func(context.Context, string, occurrence.Actual, *time.Time) {
		restarted := newHarness(t, "2026-11-18 09:20")
		restarted.st, restarted.marks, restarted.jobs = h.st, h.marks, h.jobs
		if err := restarted.Tick(); err != nil {
			again = append(again, err.Error())
		}
		restarted.d.Wait()
		again = append(again, restarted.events...)
	}
	h.tick(t, "2026-11-18 09:20")
	if len(again) > 0 {
		t.Fatalf("a restart during the run: %q", again)
	}
}

func TestAWindowThatClosesUnheardIsMissedOnce(t *testing.T) {
	h := newHarness(t, "2026-11-18 02:30")
	h.run = func(_ context.Context, name string, o occurrence.Actual, _ *time.Time) {
		for _, ev := range o.Observed() {
			h.events = append(h.events, name+" "+ev.Type+" "+ev.Data["from"].(string)[11:16]+"-"+ev.Data["until"].(string)[11:16]+" from "+ev.Stream)
		}
	}
	backup := Hook{Name: "backup-check", Hears: "pings", On: true,
		Trigger: occurrence.Trigger{Expect: occurrence.Expectation{Schedule: "0 3 * * *", Grace: time.Hour}}}
	off := backup
	off.On = false
	ticking := func(from, to string, hooks ...Hook) string {
		t.Helper()
		h.events = nil
		for h.now = at(t, from); !h.now.After(at(t, to)); h.now = h.now.Add(TickInterval) {
			h.ticking(hooks)
			h.d.Wait()
		}
		return strings.Join(h.events, "; ")
	}
	heard := func(when time.Time) {
		t.Helper()
		h.marks[backup.Name], _ = Heard(h.marks[backup.Name], backup.Name, backup.Trigger.Expect, when)
	}
	const missed = "backup-check missed 03:00-04:00 from pings"

	if got := ticking("2026-11-18 02:30", "2026-11-18 05:00", backup); got != missed {
		t.Fatalf("closed unheard: %q", got)
	}

	ticking("2026-11-19 02:30", "2026-11-19 03:10", backup)
	heard(at(t, "2026-11-19 03:10"))
	heard(at(t, "2026-11-19 03:20"))
	if got := ticking("2026-11-19 03:10", "2026-11-19 05:00", backup); got != "" {
		t.Fatalf("heard within it: %q", got)
	}

	heard(at(t, "2026-11-20 02:59"))
	if got := ticking("2026-11-20 02:30", "2026-11-20 05:00", backup); got != missed {
		t.Fatalf("heard only before it opened: %q", got)
	}

	ticking("2026-11-21 02:30", "2026-11-21 04:00", backup)
	heard(at(t, "2026-11-21 04:00").Add(-time.Second))
	if got := ticking("2026-11-21 04:00", "2026-11-21 05:00", backup); got != "" {
		t.Fatalf("heard as the clock looked: %q", got)
	}

	ticking("2026-11-22 01:00", "2026-11-22 02:00", backup)
	if got := ticking("2026-11-22 08:00", "2026-11-22 08:30", backup); got != "" {
		t.Fatalf("slept through it, judged at once on waking: %q", got)
	}
	heard(at(t, "2026-11-22 08:30"))
	if got := ticking("2026-11-22 08:30", "2026-11-22 10:00", backup); got != "" {
		t.Fatalf("slept through it, the job pinged on waking: %q", got)
	}

	if got := ticking("2026-11-25 08:00", "2026-11-25 10:00", backup); got != missed {
		t.Fatalf("days away, the latest alone, after its grace again: %q", got)
	}

	ticking("2026-11-26 02:00", "2026-11-26 03:30", off)
	if got := ticking("2026-11-26 03:30", "2026-11-26 05:00", backup); got != "" {
		t.Fatalf("turned on inside its window: %q", got)
	}
	if got := ticking("2026-11-27 02:30", "2026-11-27 05:00", backup); got != missed {
		t.Fatalf("the next one counts: %q", got)
	}

	ticking("2026-11-28 02:30", "2026-11-28 03:30", backup)
	ticking("2026-11-28 03:30", "2026-11-28 03:31")
	if got := ticking("2026-11-28 03:31", "2026-11-28 05:00", backup); got != "" {
		t.Fatalf("deleted and added again inside its window: %q", got)
	}
}

func TestEveryLandsOnFixedSlots(t *testing.T) {
	h := newHarness(t, "2026-11-18 09:00")
	h.jobs = []job{{Name: "check", Schedule: "@every 2m", Staleness: 2 * time.Minute, Enabled: true}}
	var runs []string
	for h.now = at(t, "2026-11-18 09:00").Add(10 * time.Second); h.now.Before(at(t, "2026-11-18 09:10")); h.now = h.now.Add(TickInterval) {
		h.events = nil
		_ = h.Tick()
		h.d.Wait()
		runs = append(runs, h.events...)
	}
	if got := strings.Join(runs, "; "); got != "run check Wed 09:00; run check Wed 09:02; run check Wed 09:04; run check Wed 09:06; run check Wed 09:08" {
		t.Fatalf("got %q", got)
	}

	h = newHarness(t, "2026-11-18 01:30")
	watched := Hook{Name: "heartbeat", Hears: "pings", On: true, Trigger: occurrence.Trigger{Expect: occurrence.Expectation{Schedule: "@every 1h", Grace: 10 * time.Minute}}}
	var missed []string
	h.run = func(_ context.Context, _ string, o occurrence.Actual, _ *time.Time) {
		for _, ev := range o.Observed() {
			missed = append(missed, ev.Data["from"].(string)[11:16])
		}
	}
	for h.now = at(t, "2026-11-18 01:30"); h.now.Before(at(t, "2026-11-18 05:00")); h.now = h.now.Add(TickInterval) {
		if h.now.Equal(at(t, "2026-11-18 03:05")) {
			h.marks[watched.Name], _ = Heard(h.marks[watched.Name], watched.Name, watched.Trigger.Expect, h.now)
		}
		h.ticking([]Hook{watched})
		h.d.Wait()
	}
	if got := strings.Join(missed, " "); got != "02:00 04:00" {
		t.Fatalf("missed windows: %q", got)
	}
}
