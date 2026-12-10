//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func writeExe(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func addStream(t *testing.T, a *App, name, desc, body string) streams.Stream {
	t.Helper()
	src := t.TempDir()
	writeExe(t, src, "watch", body)
	path := filepath.Join(src, streams.DescriptionFile)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := streams.In(a.Layout.Streams()).Add(name, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Trust(StreamItem(w)); err != nil {
		t.Fatal(err)
	}
	return w
}

func addHook(t *testing.T, a *App, name, file, source, body string) {
	t.Helper()
	src := t.TempDir()
	if body != "" {
		writeExe(t, src, "act", body)
	}
	path := filepath.Join(src, file)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.InitTrust(); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.In(a.Layout.Hooks()).Add(name, path, false); err != nil {
		t.Fatal(err)
	}
	x, err := a.FindHook(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
}

const recordingHook = "executable: ./act\nwrites: false\non: {stream: cal, type: meeting.started}\n"

func gotEvents(a *App, name string) []string {
	b, _ := os.ReadFile(filepath.Join(a.Layout.HookData(name), "got.jsonl"))
	var ids []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e occurrence.Observed
		if json.Unmarshal([]byte(line), &e) == nil && e.ID != "" {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func listen(t *testing.T, a *App) *pipeline {
	t.Helper()
	p := newPipeline(context.Background(), a, func() (*App, error) { return a, nil })
	p.listening = daemonPass(t, a).listening
	return p
}

func hear(p *pipeline, stream string, evs ...occurrence.Observed) {
	p.heard(context.Background(), stream, evs, time.Now())
	p.disp.Wait()
}

func event(id, typ string, at time.Time) occurrence.Observed {
	return occurrence.Observed{ID: id, Type: typ, At: at, Stream: "cal", Data: map[string]any{"title": id}}
}

func failStream(t *testing.T, p *pipeline, a *App, name string, err error) {
	t.Helper()
	st, lerr := streams.LoadState(a.Layout.StreamState())
	if lerr != nil {
		t.Fatal(lerr)
	}
	st.Of(name).Failed(err, time.Now())
	if err := st.Save(a.Layout.StreamState()); err != nil {
		t.Fatal(err)
	}
	p.runner.Load()
}

func TestHeardEventsFireHooks(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5s\n", "true\n")
	addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\n")
	p := listen(t, a)
	now := time.Now()
	hear(p, "cal", event("e1", "meeting.started", now), event("e2", "meeting.started", now), event("other", "meeting.ended", now))
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"e1", "e2"}) {
		t.Fatalf("got %v", got)
	}
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "open-meet"})
	if len(runs) != 2 || runs[0].Trigger != occurrence.OnEvent || !runs[0].Hook {
		t.Fatalf("runs %+v", runs)
	}
	e, _ := history.Get(a.Layout.History(), runs[0].ID)
	if len(e.Events) != 1 || e.Events[0].Stream != "cal" {
		t.Fatalf("the run's events: %+v", e.Events)
	}
	if err := a.SyncStatus(time.Now()); err != nil {
		t.Fatal(err)
	}
	s, _ := runstatus.Load(a.Layout.RunStatus())
	if len(s.Routines) != 0 || len(s.Hooks) != 1 || s.Hooks[0].Name != "open-meet" || s.Hooks[0].LastRun == nil {
		t.Fatalf("run status: %+v", s)
	}
}

func TestPolledEventsFireHooks(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5s\n", `
echo '{"id":"e1","type":"meeting.started","data":{"title":"Standup"}}'
echo "{\"id\":\"given-$PA_CURSOR\",\"type\":\"meeting.started\"}"
echo '{"cursor":"c1"}'
`)
	addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\n")
	poll := func(want int) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		p := newPipeline(context.Background(), a, func() (*App, error) { return a, nil })
		p.sync(ctx, a, daemonPass(t, a).listening)
		waitUntil(t, "the poll's events", func() bool { return len(gotEvents(a, "open-meet")) == want })
		cancel()
		p.stop()
	}
	poll(2)
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"e1", "given-"}) {
		t.Fatalf("got %v", got)
	}
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "open-meet"})
	if len(runs) != 2 || runs[0].Trigger != occurrence.OnEvent || !runs[0].Hook {
		t.Fatalf("runs %+v", runs)
	}
	e, _ := history.Get(a.Layout.History(), runs[0].ID)
	if len(e.Events) != 1 || e.Events[0].Stream != "cal" {
		t.Fatalf("the run's events: %+v", e.Events)
	}
	st, err := streams.LoadState(a.Layout.StreamState())
	if err != nil || st.Streams["cal"].Cursor != "c1" {
		t.Fatalf("state %+v %v", st, err)
	}
	st.Streams["cal"].LastPollAt = nil
	if err := st.Save(a.Layout.StreamState()); err != nil {
		t.Fatal(err)
	}
	poll(3)
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"e1", "given-", "given-c1"}) {
		t.Fatalf("the next poll: %v", got)
	}
}

func TestAFailingStreamIsTheHooksProblem(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\n")
	failStream(t, listen(t, a), a, "cal", errors.New("its stream ended: exit status 1"))
	x, _ := a.FindHook("open-meet")
	rd := a.Assess(x)
	if len(rd.Problems) != 1 || !strings.Contains(rd.Problems[0].Text, "its stream cal is failing") {
		t.Fatalf("problems %+v", rd.Problems)
	}
}

func TestStaleEventsAreDropped(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5s\n", "true\n")
	addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook+"staleness: 2m\n", "cat >> got.jsonl\n")
	hear(listen(t, a), "cal", event("old", "meeting.started", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)), event("fresh", "meeting.started", time.Now()))
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"fresh"}) {
		t.Fatalf("got %v", got)
	}
}

func TestRateLimitAndLoopPause(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook+"rate: 1\n", "cat >> got.jsonl\n")
	e := newPipeline(context.Background(), a, func() (*App, error) { return a, nil })
	fire := func(id string) {
		ev := occurrence.Observed{ID: id, Type: "meeting.started", At: time.Now(), Stream: "cal"}
		submit(e, "open-meet", ev)
	}
	fire("1")
	fire("2")
	fire("3")
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"1"}) {
		t.Fatalf("got %v", got)
	}
	fire("4")
	x, _ := a.FindHook("open-meet")
	c, _ := a.RunConfig(x)
	if c.Enabled {
		t.Fatal("not paused")
	}
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "open-meet"})
	if len(runs) != 4 || runs[1].Outcome != runstatus.OutcomeMissed || !strings.Contains(runs[1].Reason, "its rate") || runs[0].Outcome != runstatus.OutcomeSkipped || !strings.Contains(runs[0].Reason, "paused") ||
		!strings.Contains(runs[0].Reason, "hooks resume open-meet") {
		t.Fatalf("runs %+v", runs)
	}
	if got := gotEvents(a, "open-meet"); len(got) != 1 {
		t.Fatalf("it ran again: %v", got)
	}
	f, err := notifications.Load(a.Layout.Notifications())
	if err != nil || len(f.Notifications) != 1 || !f.Notifications[0].Hook || f.Notifications[0].Routine != "open-meet" {
		t.Fatalf("notifications %+v %v", f, err)
	}
}

func TestPausingLeavesListenersBeingHeardIntact(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addHook(t, a, "alpha", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\n")
	addHook(t, a, "zulu", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\n")
	p := listen(t, a)
	p.mu.Lock()
	heard := p.listening["cal"]
	p.mu.Unlock()
	if len(heard) != 2 {
		t.Fatalf("listening: %+v", heard)
	}
	x, err := a.FindHook(heard[0].x.Name())
	if err != nil {
		t.Fatal(err)
	}
	p.pause(a, x, occurrence.Of(x.Name(), occurrence.OnEvent, event("e1", "meeting.started", time.Now())), 4, 1, "")
	for i, l := range heard {
		if l.x == nil {
			t.Fatalf("listener %d of a pass being heard was cleared by the pause", i)
		}
	}
	if got := p.listening["cal"]; len(got) != 1 || got[0].x.Name() == x.Name() {
		t.Fatalf("still listening after the pause: %+v", got)
	}

	b := testApp(t)
	addStream(t, b, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addHook(t, b, "open-meet", hooks.DescriptionFile, recordingHook+"rate: 10\n", "cat >> got.jsonl\nwhile [ ! -e go ]; do sleep 0.01; done\n")
	q := listen(t, b)
	burst := make([]occurrence.Observed, 300)
	for i := range burst {
		burst[i] = event(fmt.Sprint(i), "meeting.started", time.Now())
	}
	q.heard(context.Background(), "cal", burst, time.Now())
	if err := os.WriteFile(filepath.Join(b.Layout.HookData("open-meet"), "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	q.disp.Wait()
	runs, _ := history.List(b.Layout.History(), history.Filter{Routine: "open-meet"})
	pauses := 0
	for _, r := range runs {
		if r.Outcome == runstatus.OutcomeSkipped && strings.Contains(r.Reason, "paused") {
			pauses++
		}
	}
	if pauses != 1 {
		t.Fatalf("one burst paused it %d times", pauses)
	}
}

func TestPausingDropsWaitingEvents(t *testing.T) {
	for _, pause := range []string{"hook", "stream"} {
		t.Run(pause, func(t *testing.T) {
			a := testApp(t)
			w := addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
			addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\nwhile [ ! -e go ]; do sleep 0.01; done\n")
			p := listen(t, a)
			ctx := context.Background()
			p.heard(ctx, "cal", []occurrence.Observed{event("1", "meeting.started", time.Now())}, time.Now())
			waitUntil(t, "the first run", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
			p.heard(ctx, "cal", []occurrence.Observed{event("2", "meeting.started", time.Now()), event("3", "meeting.started", time.Now())}, time.Now())
			x := StreamItem(w)
			if pause == "hook" {
				h, err := a.FindHook("open-meet")
				if err != nil {
					t.Fatal(err)
				}
				x = h
			}
			if err := a.SetEnabled(x, false); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(a.Layout.HookData("open-meet"), "go"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			p.disp.Wait()
			if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"1"}) {
				t.Fatalf("ran after the %s was paused: %v", pause, got)
			}
			if p.disp.Busy("open-meet") {
				t.Fatal("still busy")
			}
		})
	}
}

func TestWhatWaitedAtShutdownIsMissedNotInterrupted(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\nwhile [ ! -e go ]; do sleep 0.01; done\n")
	ctx, stop := context.WithCancel(context.Background())
	p := newPipeline(ctx, a, func() (*App, error) { return a, nil })
	p.listening = daemonPass(t, a).listening
	p.heard(context.Background(), "cal", []occurrence.Observed{event("1", "meeting.started", time.Now())}, time.Now())
	waitUntil(t, "the first run", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
	p.heard(context.Background(), "cal", []occurrence.Observed{event("2", "meeting.started", time.Now()), event("3", "meeting.started", time.Now())}, time.Now())
	stop()
	p.disp.Wait()
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"1"}) {
		t.Fatalf("ran after the scheduler stopped: %v", got)
	}
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "open-meet"})
	var missed []string
	for _, r := range runs {
		switch {
		case r.Outcome == runstatus.OutcomeMissed && strings.Contains(r.Reason, "before its turn"):
			missed = append(missed, r.Occurrence)
		case strings.Contains(r.Reason, "interrupted") && r.Occurrence != "cal:1":
			t.Fatalf("an event that never started recorded as %s: %+v", r.Reason, r)
		}
	}
	if len(missed) != 2 {
		t.Fatalf("runs %+v", runs)
	}
}

func TestPausingAStreamLeavesARoutineQueuedBehindItsWork(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "inbox", "executable: ./watch\nmode: live\n", "true\n")
	addHook(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: inbox}\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	x := writeGapsRoutine(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\nautonomator.staleness: 1h\nautonomator.outcome: {done: It is done, nothingToDo: []}\n")
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	p := listen(t, a)
	streamCtx, stopStream := context.WithCancel(context.Background())
	p.heard(streamCtx, "inbox", []occurrence.Observed{{ID: "1", Type: "email.received", At: time.Now(), Stream: "inbox"}}, time.Now())
	<-m.started
	c, err := a.RunConfig(x)
	if err != nil {
		t.Fatal(err)
	}
	p.disp.Submit(context.Background(), dueOf(c, occurrence.At("standup", occurrence.Scheduled, time.Now())))
	stopStream()
	close(m.gate)
	p.disp.Wait()
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "standup"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeSuccess {
		t.Fatalf("the routine queued behind the stream's work: %+v", runs)
	}
}

func TestWaitingForTheRunQueueAtShutdownIsMissed(t *testing.T) {
	a := testApp(t)
	useModel(t, a, &fakeModel{})
	x := writeGapsRoutine(t, a, "standup", "autonomator.outcome: {done: It is done, nothingToDo: []}\n")
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	unlock, err := filelock.Lock(a.Layout.RunQueueLock(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	was := turnPoll
	turnPoll = time.Millisecond
	t.Cleanup(func() { turnPoll = was })
	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, stop)
	if _, err := a.Run(ctx, x, RunOptions{Occurrence: occurrence.At("standup", occurrence.Scheduled, time.Now())}); err == nil {
		t.Fatal("it ran")
	}
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "standup"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeMissed || !strings.Contains(runs[0].Reason, "before its turn") {
		t.Fatalf("runs %+v", runs)
	}
}

func submit(p *pipeline, name string, evs ...occurrence.Observed) {
	p.disp.Submit(context.Background(), dueOf(RunConfig{Trigger: occurrence.Trigger{Staleness: time.Hour}}, occurrence.Of(name, occurrence.OnEvent, evs...)))
	p.disp.Wait()
}

type fakeModel struct {
	gate, started chan struct{}
	mu            sync.Mutex
	jobs          []llm.Job
}

func (*fakeModel) Name() string { return "fake" }

func (f *fakeModel) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	f.mu.Lock()
	first := len(f.jobs) == 0
	f.jobs = append(f.jobs, j)
	f.mu.Unlock()
	if first {
		if f.started != nil {
			close(f.started)
		}
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	for _, tool := range j.Tools {
		if tool.Name == llm.OutcomeTool {
			_, _ = tool.Call(ctx, map[string]any{"outcome": "done"})
		}
	}
	return &llm.Output{Text: "ok"}, nil
}

type modelBackend struct {
	llm.Backend
	m llm.Runner
}

func (b *modelBackend) New() (llm.Runner, error) { return b.m, nil }
func (*modelBackend) Ready() (string, string)    { return "", "" }
func (*modelBackend) PlanUsage(context.Context) ([]usage.Limit, error) {
	return nil, usage.Unreadable("no plan in tests")
}

func useModel(t *testing.T, a *App, m llm.Runner) {
	t.Cleanup(registry.ReplaceForTests(claudecode.Name, func(e llm.Env) llm.Backend {
		return &modelBackend{Backend: claudecode.New(e), m: m}
	}))
	if _, err := (settings.Store{Path: a.Layout.Config()}).Set("llm.backend", "claude-code"); err != nil {
		t.Fatal(err)
	}
}

func TestBatching(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "inbox", "executable: ./watch\nmode: live\n", "true\n")
	addHook(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: inbox}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo. {{> memories}}\n", "")
	p := listen(t, a)
	if len(p.listening["inbox"]) != 1 {
		t.Fatalf("listening: %+v", p.listening)
	}
	ev := func(id string) occurrence.Observed {
		return occurrence.Observed{ID: id, Type: "email.received", At: time.Now(), Stream: "inbox"}
	}
	ctx := context.Background()
	p.heard(ctx, "inbox", []occurrence.Observed{ev("1")}, time.Now())
	<-m.started
	p.heard(ctx, "inbox", []occurrence.Observed{ev("2")}, time.Now())
	p.heard(ctx, "inbox", []occurrence.Observed{ev("3"), ev("4")}, time.Now())
	close(m.gate)
	p.disp.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := func(j llm.Job) []string {
		var out []string
		for _, e := range j.Input["events"].([]any) {
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(e.(map[string]any)["id"].(string), UntrustedOpen), UntrustedClose))
		}
		return out
	}
	if len(m.jobs) != 2 {
		t.Fatalf("runs: %d", len(m.jobs))
	}
	if got := ids(m.jobs[0]); !slices.Equal(got, []string{"1"}) {
		t.Fatalf("first run: %v", got)
	}
	if got := ids(m.jobs[1]); !slices.Equal(got, []string{"2", "3", "4"}) {
		t.Fatalf("the batch: %v", got)
	}
}

func TestHookThatCantStartRecordsFailure(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\n")
	e := newPipeline(context.Background(), a, func() (*App, error) { return nil, errors.New("config.yaml is broken") })
	submit(e, "open-meet", occurrence.Observed{ID: "1", Type: "meeting.started", At: time.Now(), Stream: "cal"})
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "open-meet"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeFailed || !strings.Contains(runs[0].Reason, "config.yaml is broken") || !runs[0].Hook {
		t.Fatalf("runs %+v", runs)
	}
}

func TestMissedRecordedOnce(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addHook(t, a, "open-meet", hooks.DescriptionFile, recordingHook, "cat >> got.jsonl\n")
	e := newPipeline(context.Background(), a, func() (*App, error) { return a, nil })
	old := occurrence.Observed{ID: "1", Type: "meeting.started", At: time.Now().Add(-2 * time.Hour), Stream: "cal"}
	submit(e, "open-meet", old)
	submit(e, "open-meet", old)
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "open-meet"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeMissed || !strings.Contains(runs[0].Reason, "past its staleness") {
		t.Fatalf("runs %+v", runs)
	}
}

func TestMissedScheduledRunRecordedOnce(t *testing.T) {
	a := testApp(t)
	writeGapsRoutine(t, a, "standup", "autonomator.schedule: \"20 9 * * *\"\n")
	if err := a.InitTrust(); err != nil {
		t.Fatal(err)
	}
	p := newPipeline(context.Background(), a, func() (*App, error) { return a, nil })
	tick := func(now time.Time) {
		t.Helper()
		ps, err := a.plan(nil, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.tick(context.Background(), ps); err != nil {
			t.Fatal(err)
		}
	}
	morning := time.Date(2026, 11, 18, 9, 0, 0, 0, time.Local)
	tick(morning)
	before, err := os.ReadFile(a.Layout.SchedulerState())
	if err != nil {
		t.Fatal(err)
	}
	tick(morning.Add(3 * time.Hour))
	if err := os.WriteFile(a.Layout.SchedulerState(), before, 0o600); err != nil {
		t.Fatal(err)
	}
	tick(morning.Add(3*time.Hour + time.Minute))
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "standup"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeMissed || !runs[0].StartedAt.Equal(morning.Add(20*time.Minute)) {
		t.Fatalf("runs %+v", runs)
	}
}

func TestDeletedHookRecordsNothing(t *testing.T) {
	a := testApp(t)
	e := newPipeline(context.Background(), a, func() (*App, error) { return a, nil })
	submit(e, "gone", occurrence.Observed{ID: "1", Type: "meeting.started", At: time.Now(), Stream: "cal"})
	submit(e, "gone", occurrence.Observed{ID: "2", Type: "meeting.started", At: time.Now().Add(-2 * time.Hour), Stream: "cal"})
	runs, _ := history.List(a.Layout.History(), history.Filter{Routine: "gone"})
	s, _ := runstatus.Load(a.Layout.RunStatus())
	if len(runs) != 0 || s.LastRun("gone") != nil {
		t.Fatalf("recorded a run of what no folder has: %+v", runs)
	}
}
