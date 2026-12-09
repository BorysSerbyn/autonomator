package scheduler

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

type harness struct {
	s *Scheduler
	d *dispatch.Dispatcher
	// run and queued are the dispatcher's Run and Queued, as a job's.
	run    func(ctx context.Context, j Job, o occurrence.Occurrence, queuedAt *time.Time)
	queued func(name string, o occurrence.Occurrence, at time.Time)
	now    time.Time
	jobs   []Job
	events []string
	// runTakes advances the clock during each run.
	runTakes time.Duration
}

func newHarness(t *testing.T, now string) *harness {
	h := &harness{now: at(t, now)}
	h.run = func(_ context.Context, j Job, o occurrence.Occurrence, _ *time.Time) {
		h.events = append(h.events, "run "+j.Name+" "+o.At.Format("Mon 15:04"))
		h.now = h.now.Add(h.runTakes)
	}
	h.d = &dispatch.Dispatcher{
		Run: func(ctx context.Context, d dispatch.Due) {
			h.run(ctx, Job{Name: d.Target, Staleness: d.Staleness, Parallel: d.Parallel}, d.Occurrence, d.QueuedAt)
		},
		Missed: func(d dispatch.Due, _ time.Duration) {
			h.events = append(h.events, "missed "+d.Target+" "+d.Occurrence.At.Format("Mon 15:04"))
		},
		Queued: func(d dispatch.Due) {
			if h.queued != nil {
				h.queued(d.Target, d.Occurrence, *d.QueuedAt)
			}
		},
		Now: func() time.Time { return h.now },
	}
	h.s = &Scheduler{
		StatePath:  filepath.Join(t.TempDir(), "state.json"),
		Jobs:       func() ([]Job, error) { return h.jobs, nil },
		Dispatcher: h.d,
		Now:        func() time.Time { return h.now },
	}
	return h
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
	if err := h.s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.d.Wait()
	return strings.Join(h.events, "; ")
}

var (
	standup = Job{Name: "standup", Schedule: "20 9 * * 1-5", Staleness: 10 * time.Minute, Enabled: true}
	digest  = Job{Name: "digest", Schedule: "20 9 * * 1-5", Staleness: 12 * time.Hour, Enabled: true}
)

func TestRunsOnceAtItsTime(t *testing.T) {
	h := newHarness(t, "2026-11-18 09:00")
	h.jobs = []Job{standup}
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
	h.jobs = []Job{standup, digest}
	h.tick(t, "2026-11-18 08:00")
	// Asleep from 8:00 to 9:45: standup is stale (10m), digest catches up.
	if got := h.tick(t, "2026-11-18 09:45"); got != "missed standup Wed 09:20; run digest Wed 09:20" {
		t.Fatalf("got %q", got)
	}
}

func TestTightestStalenessFirstAndRecheck(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	h.jobs = []Job{digest, standup}
	h.tick(t, "2026-11-18 08:00")
	if got := h.tick(t, "2026-11-18 09:20"); got != "run standup Wed 09:20; run digest Wed 09:20" {
		t.Fatalf("order: %q", got)
	}

	// A slow first run makes the next one stale before it starts.
	h2 := newHarness(t, "2026-11-18 08:00")
	slow := Job{Name: "a-slow", Schedule: "20 9 * * 1-5", Staleness: 5 * time.Minute, Enabled: true}
	h2.jobs = []Job{slow, standup}
	h2.runTakes = 12 * time.Minute
	h2.tick(t, "2026-11-18 08:00")
	if got := h2.tick(t, "2026-11-18 09:20"); got != "run a-slow Wed 09:20; missed standup Wed 09:20" {
		t.Fatalf("recheck: %q", got)
	}
}

func TestFirstStartAndLongOutage(t *testing.T) {
	// First ever start, 2 minutes after the occurrence: runs.
	h := newHarness(t, "2026-11-18 09:22")
	h.jobs = []Job{standup}
	if got := h.tick(t, "2026-11-18 09:22"); got != "run standup Wed 09:20" {
		t.Fatalf("first start in window: %q", got)
	}
	// First ever start long after: nothing (no history to call it missed).
	h = newHarness(t, "2026-11-18 11:00")
	h.jobs = []Job{standup}
	if got := h.tick(t, "2026-11-18 11:00"); got != "" {
		t.Fatalf("first start late: %q", got)
	}
	// Off over a weekend: only the latest occurrence counts, once.
	if got := h.tick(t, "2026-11-23 09:25"); got != "run standup Mon 09:20" {
		t.Fatalf("after outage: %q", got)
	}
}

func TestDisabledBuildsNoBacklog(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	off := standup
	off.Enabled = false
	h.jobs = []Job{off}
	if got := h.tick(t, "2026-11-18 09:20"); got != "" {
		t.Fatalf("disabled ran: %q", got)
	}
	h.jobs = []Job{standup}
	if got := h.tick(t, "2026-11-18 09:22"); got != "" {
		t.Fatalf("re-enabled ran an occurrence from while disabled: %q", got)
	}
}

func TestRunsGetScheduleOccurrences(t *testing.T) {
	h := newHarness(t, "2026-11-18 09:00")
	h.jobs = []Job{standup}
	var got occurrence.Occurrence
	h.run = func(_ context.Context, _ Job, o occurrence.Occurrence, _ *time.Time) { got = o }
	h.tick(t, "2026-11-18 09:20")
	if got.Trigger != occurrence.Schedule || got.ID != "schedule:2026-11-18T09:20:00" || !got.At.Equal(at(t, "2026-11-18 09:20")) {
		t.Fatalf("occurrence %+v", got)
	}
}

// The state file is versioned: one it doesn't know is an error, not a fresh
// start that would re-run handled occurrences.
func TestStateVersion(t *testing.T) {
	h := newHarness(t, "2026-11-18 09:21")
	h.jobs = []Job{standup}
	if got := h.tick(t, "2026-11-18 09:20"); got != "run standup Wed 09:20" {
		t.Fatalf("first tick: %q", got)
	}
	b, _ := os.ReadFile(h.s.StatePath)
	if !strings.Contains(string(b), `"version": 2`) || !strings.Contains(string(b), `"schedule"`) {
		t.Fatalf("state: %s", b)
	}
	if err := os.WriteFile(h.s.StatePath, []byte(`{"version": 9, "routines": {}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.load(); err == nil || !strings.Contains(err.Error(), "unknown state version") {
		t.Fatalf("unknown version: %v", err)
	}
}

// Parallel routines run at the same time, alongside the queue.
func TestParallelRunsOverlap(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	a := Job{Name: "pa", Schedule: "20 9 * * *", Staleness: time.Hour, Enabled: true, Parallel: true}
	b := Job{Name: "pb", Schedule: "20 9 * * *", Staleness: time.Hour, Enabled: true, Parallel: true}
	h.jobs = []Job{a, b}
	h.tick(t, "2026-11-18 08:00")
	started := make(chan string, 2)
	release := make(chan struct{})
	h.run = func(_ context.Context, j Job, _ occurrence.Occurrence, _ *time.Time) {
		started <- j.Name
		<-release
	}
	h.now = at(t, "2026-11-18 09:20")
	if err := h.s.Tick(context.Background()); err != nil {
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

// A routine never overlaps itself: its next occurrence waits for its run, and is
// missed once it's past its staleness.
func TestBusyRoutinesOccurrenceWaits(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	every := Job{Name: "p", Schedule: "*/10 * * * *", Staleness: 15 * time.Minute, Enabled: true, Parallel: true}
	h.jobs = []Job{every}
	h.tick(t, "2026-11-18 08:00")
	release := make(chan struct{})
	var runs []string
	var mu sync.Mutex
	h.run = func(_ context.Context, _ Job, o occurrence.Occurrence, _ *time.Time) {
		mu.Lock()
		runs = append(runs, o.At.Format("15:04"))
		mu.Unlock()
		<-release
	}
	h.now = at(t, "2026-11-18 08:10")
	_ = h.s.Tick(context.Background()) // starts the 08:10 run, which keeps going
	h.now = at(t, "2026-11-18 08:20")
	_ = h.s.Tick(context.Background()) // 08:20 is due, but p is still running
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if len(runs) != 1 {
		t.Fatalf("overlapped itself: %v", runs)
	}
	mu.Unlock()
	close(release)
	h.d.Wait()
	// Done at 08:22: the waiting 08:20 occurrence is still fresh, so it runs now.
	if got := h.tick(t, "2026-11-18 08:22"); got != "" || len(runs) != 2 || runs[1] != "08:20" {
		t.Fatalf("waiting occurrence: %q %v", got, runs)
	}
}

func TestQueuedCallback(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	h.jobs = []Job{standup, digest}
	h.tick(t, "2026-11-18 08:00")
	var queued []string
	h.queued = func(name string, _ occurrence.Occurrence, _ time.Time) { queued = append(queued, name) }
	h.tick(t, "2026-11-18 09:20")
	if len(queued) != 1 || queued[0] != "digest" {
		t.Fatalf("queued = %v; the second of two due queued routines waits", queued)
	}
}

// A routine still waiting in the queue can be dropped (stopped) before it runs.
func TestDropWaiting(t *testing.T) {
	h := newHarness(t, "2026-11-18 08:00")
	h.jobs = []Job{standup, digest}
	h.tick(t, "2026-11-18 08:00")
	release := make(chan struct{})
	ran := make(chan string, 2)
	h.run = func(_ context.Context, j Job, _ occurrence.Occurrence, _ *time.Time) {
		ran <- j.Name
		<-release
	}
	h.now = at(t, "2026-11-18 09:20")
	_ = h.s.Tick(context.Background())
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

// A routine's occurrences are its schedule's while it was on: from when it was
// first turned on (not one before, within its staleness or not), less the
// time it was paused, afresh when its schedule changes or its runs come to
// stand alone; one never turned on, or whose runs supersede, has none.
func TestOccurrencesWhileOn(t *testing.T) {
	daily := Job{Name: "sheet", Schedule: "0 9 * * *", Staleness: time.Hour, Enabled: false, Window: 14 * 24 * time.Hour, StandsAlone: true}
	h := newHarness(t, "2026-11-16 08:00")
	h.jobs = []Job{daily}
	occurrences := func(now string) string {
		t.Helper()
		on, ok, err := LoadOn(h.s.StatePath, "sheet")
		if err != nil || !ok {
			return fmt.Sprint(ok, err)
		}
		var got []string
		for o := range on.Past(at(t, now)) {
			got = append([]string{o.At.Format("Mon")}, got...)
		}
		return strings.Join(got, " ")
	}
	h.tick(t, "2026-11-16 08:00")
	if got := occurrences("2026-11-16 08:00"); got != "false <nil>" {
		t.Fatalf("never turned on: %q", got)
	}
	daily.Enabled = true
	h.jobs = []Job{daily}
	h.tick(t, "2026-11-16 09:30") // Mon: on after its occurrence
	paused := daily
	paused.Enabled = false
	h.jobs = []Job{paused}
	h.tick(t, "2026-11-17 08:00") // Tue's and Wed's occurrences paused
	h.jobs = []Job{daily}
	h.tick(t, "2026-11-19 08:00")
	if got := occurrences("2026-11-20 10:00"); got != "Thu Fri" {
		t.Fatalf("occurrences: %q", got)
	}
	daily.Schedule = "0 10 * * *"
	h.jobs = []Job{daily}
	h.tick(t, "2026-11-21 12:00")
	if got := occurrences("2026-11-22 12:00"); got != "Sun" {
		t.Fatalf("after a schedule change: %q", got)
	}
	daily.StandsAlone = false
	h.jobs = []Job{daily}
	h.tick(t, "2026-11-23 12:00")
	if got := occurrences("2026-11-23 12:00"); got != "false <nil>" {
		t.Fatalf("superseding: %q", got)
	}
	daily.StandsAlone = true
	h.jobs = []Job{daily}
	h.tick(t, "2026-11-24 09:30")
	if got := occurrences("2026-11-25 12:00"); got != "Tue Wed" {
		t.Fatalf("standing alone again: %q", got)
	}
}
