package clock

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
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
	h := Hook{Name: j.Name, Trigger: occurrence.Trigger{Schedule: j.Schedule, Staleness: j.Staleness}, On: j.Enabled}
	if j.StandsAlone {
		h.Keep = j.Window
	}
	return h
}

type harness struct {
	c        *Clock
	d        *dispatch.Dispatcher
	run      func(ctx context.Context, name string, o occurrence.Actual, queuedAt *time.Time)
	queued   func(name string, o occurrence.Actual, at time.Time)
	now      time.Time
	jobs     []job
	events   []string
	runTakes time.Duration
}

func newHarness(t *testing.T, now string) *harness {
	h := &harness{now: at(t, now)}
	h.run = func(_ context.Context, name string, o occurrence.Actual, _ *time.Time) {
		h.events = append(h.events, "run "+name+" "+o.At().Format("Mon 15:04"))
		h.now = h.now.Add(h.runTakes)
	}
	h.d = &dispatch.Dispatcher{
		Run: func(ctx context.Context, d dispatch.Due) { h.run(ctx, d.Hook(), d.Occurrence, d.QueuedAt) },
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
	h.c = &Clock{StatePath: filepath.Join(t.TempDir(), "state.json"), Busy: h.d.Busy}
	return h
}

func (h *harness) Tick() error {
	var hooks []Hook
	parallel := map[string]bool{}
	staleness := map[string]time.Duration{}
	for _, j := range h.jobs {
		hooks = append(hooks, j.hook())
		parallel[j.Name], staleness[j.Name] = j.Parallel, j.Staleness
	}
	due, missed, err := h.c.Tick(hooks, h.now)
	if err != nil {
		return err
	}
	dues := make([]dispatch.Due, 0, len(due))
	for _, o := range due {
		dues = append(dues, dispatch.Due{Occurrence: o, Staleness: staleness[o.Hook], Parallel: parallel[o.Hook]})
	}
	for _, o := range missed {
		h.d.Missed(dispatch.Due{Occurrence: o}, h.now.Sub(o.At()))
	}
	h.d.SubmitAll(context.Background(), dues)
	return nil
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

func TestTightestStalenessFirstAndRecheck(t *testing.T) {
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

func TestRunsGetScheduleOccurrences(t *testing.T) {
	h := newHarness(t, "2026-11-18 09:00")
	h.jobs = []job{standup}
	var got occurrence.Actual
	h.run = func(_ context.Context, _ string, o occurrence.Actual, _ *time.Time) { got = o }
	h.tick(t, "2026-11-18 09:20")
	if got.Trigger != occurrence.Scheduled || got.ID() != "schedule:2026-11-18T09:20:00" || !got.At().Equal(at(t, "2026-11-18 09:20")) {
		t.Fatalf("occurrence %+v", got)
	}
}

func TestStateVersion(t *testing.T) {
	h := newHarness(t, "2026-11-18 09:21")
	h.jobs = []job{standup}
	if got := h.tick(t, "2026-11-18 09:20"); got != "run standup Wed 09:20" {
		t.Fatalf("first tick: %q", got)
	}
	b, _ := os.ReadFile(h.c.StatePath)
	if !strings.Contains(string(b), `"version": 2`) || !strings.Contains(string(b), `"schedule"`) {
		t.Fatalf("state: %s", b)
	}
	if err := os.WriteFile(h.c.StatePath, []byte(`{"version": 9, "routines": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.Tick(); err == nil || !strings.Contains(err.Error(), "unknown state version") {
		t.Fatalf("unknown version: %v", err)
	}
}

func TestParallelRunsOverlap(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	a := job{Name: "pa", Schedule: "20 9 * * *", Staleness: time.Hour, Enabled: true, Parallel: true}
	b := job{Name: "pb", Schedule: "20 9 * * *", Staleness: time.Hour, Enabled: true, Parallel: true}
	h.jobs = []job{a, b}
	h.tick(t, "2026-11-18 08:00")
	started := make(chan string, 2)
	release := make(chan struct{})
	h.run = func(_ context.Context, name string, _ occurrence.Actual, _ *time.Time) {
		started <- name
		<-release
	}
	h.now = at(t, "2026-11-18 09:20")
	if err := h.Tick(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("parallel routines didn't run at the same time")
		}
	}
	close(release)
	h.d.Wait()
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
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if len(runs) != 1 {
		t.Fatalf("overlapped itself: %v", runs)
	}
	mu.Unlock()
	close(release)
	h.d.Wait()
	if got := h.tick(t, "2026-11-18 08:22"); got != "" || len(runs) != 2 || runs[1] != "08:20" {
		t.Fatalf("waiting occurrence: %q %v", got, runs)
	}
}

func TestQueuedCallback(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	h.jobs = []job{standup, digest}
	h.tick(t, "2026-11-18 08:00")
	var queued []string
	h.queued = func(name string, _ occurrence.Actual, _ time.Time) { queued = append(queued, name) }
	h.tick(t, "2026-11-18 09:20")
	if len(queued) != 1 || queued[0] != "digest" {
		t.Fatalf("queued = %v; the second of two due queued routines waits", queued)
	}
}

func TestDropWaiting(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	h.jobs = []job{standup, digest}
	h.tick(t, "2026-11-18 08:00")
	release := make(chan struct{})
	ran := make(chan string, 2)
	h.run = func(_ context.Context, name string, _ occurrence.Actual, _ *time.Time) {
		ran <- name
		<-release
	}
	h.now = at(t, "2026-11-18 09:20")
	_ = h.Tick()
	if first := <-ran; first != "standup" {
		t.Fatalf("first = %s", first)
	}
	if _, ok := h.d.Drop("digest"); !ok {
		t.Fatal("digest wasn't waiting")
	}
	if _, ok := h.d.Drop("standup"); ok {
		t.Fatal("dropped a run already handed over")
	}
	close(release)
	h.d.Wait()
	select {
	case name := <-ran:
		t.Fatalf("%s ran after being dropped", name)
	default:
	}
}

func TestOccurrencesWhileOn(t *testing.T) {
	daily := job{Name: "sheet", Schedule: "0 9 * * *", Staleness: time.Hour, Enabled: false, Window: 14 * 24 * time.Hour, StandsAlone: true}
	h := newHarness(t, "2026-11-16 08:00")
	h.jobs = []job{daily}
	occurrences := func(now string) string {
		t.Helper()
		on, ok, err := Listening(h.c.StatePath, "sheet")
		if err != nil || !ok {
			return fmt.Sprint(ok, err)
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
