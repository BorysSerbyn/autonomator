//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/datasets"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
)

func writeExe(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func addStream(t *testing.T, a *App, name, desc, body string) streams.Definition {
	t.Helper()
	src := t.TempDir()
	writeExe(t, src, "watch", body)
	path := filepath.Join(src, streams.File)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeStream(a, name, path); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	x, err := a.find(Streams, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.TrustNow(x.Name()); err != nil {
		t.Fatal(err)
	}
	return x.(*streamDefinition).Definition
}

func addOnEvents(t *testing.T, a *App, name, file, source, body string) {
	t.Helper()
	src := t.TempDir()
	if body != "" {
		writeExe(t, src, "act", body)
	}
	path := filepath.Join(src, file)
	if err := os.WriteFile(path, []byte(listingProviders(source)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeAdd(a, name, path); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	x, err := a.InstalledAutomation(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.TrustNow(x.Name()); err != nil {
		t.Fatal(err)
	}
}

const recordingHook = "executable: ./act\nwrites: false\non: {stream: cal, type: meeting.started}\n"

func gotEvents(a *App, name string) []string {
	b, _ := os.ReadFile(filepath.Join(a.Layout.ProgramData(name), "got.jsonl"))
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
	p := pipelineOf(t, a)
	loaded(a)
	return p
}

func hear(p *pipeline, stream string, evs ...occurrence.Observed) {
	p.prints(stream, evs)
	p.sequencer.Going.Wait()
}

func event(id, typ string, at time.Time) occurrence.Observed {
	return occurrence.Observed{ID: id, Type: typ, At: at, Stream: "cal", Data: map[string]any{"title": id}}
}

func failStream(t *testing.T, p *pipeline, name string, err error) {
	t.Helper()
	p.a.graph.hasRead(name, streams.Read{At: time.Now(), Failed: said.TextOf(err)})
}

func TestRateLimitAndLoopPause(t *testing.T) {
	a := testApp(t)
	judgingOnChange(t, a)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"rate: 1\n", "cat >> got.jsonl\n")
	e := listen(t, a)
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
	runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "open-meet"})
	if len(runs) != 4 || runs[1].Outcome != runstatus.OutcomeMissed || !strings.Contains(runs[1].Reason, "its rate") || runs[0].Outcome != runstatus.OutcomeSkipped || !strings.Contains(runs[0].Reason, "autono automations resume open-meet") {
		t.Fatalf("runs %+v", runs)
	}
	if got := gotEvents(a, "open-meet"); len(got) != 1 {
		t.Fatalf("it ran again: %v", got)
	}
	f, err := asked(a).Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
	if err != nil || len(f.Notifications) != 1 || f.Notifications[0].Hook != "open-meet" {
		t.Fatalf("notifications %+v %v", f, err)
	}
	s, reasons := reasonTexts(t, a)
	if e := s.Row("open-meet"); e.Enabled || e.Health != runstatus.HealthError || !slices.ContainsFunc(reasons, func(r string) bool { return strings.HasPrefix(r, "open-meet was paused: ") }) || problemSaying(e.Problems, "open-meet was paused: ") == nil {
		t.Fatalf("paused past its rate, it isn't red: %+v %v", e, reasons)
	}
	if _, err := asked(a).SetEnabled(Hooks, "open-meet", true); err != nil {
		t.Fatal(err)
	}
	if _, err := asked(a).SetEnabled(Hooks, "open-meet", false); err != nil {
		t.Fatal(err)
	}
	if s, reasons := reasonTexts(t, a); s.Row("open-meet").Health != runstatus.HealthNone || slices.ContainsFunc(reasons, func(r string) bool { return strings.Contains(r, "paused") }) {
		t.Fatalf("paused by me, it isn't calm: %+v %v", s.Row("open-meet"), reasons)
	}
}

func TestABurstPausesItOnce(t *testing.T) {
	b := testApp(t)
	addStream(t, b, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, b, "open-meet", "routine.yaml", recordingHook+"rate: 10\n", "cat >> got.jsonl\n"+untilExists("go"))
	q := listen(t, b)
	burst := make([]occurrence.Observed, 300)
	for i := range burst {
		burst[i] = event(fmt.Sprint(i), "meeting.started", time.Now())
	}
	q.prints("cal", burst)
	if err := os.MkdirAll(b.Layout.ProgramData("open-meet"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.Layout.ProgramData("open-meet"), "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	q.sequencer.Going.Wait()
	outcomes, _ := ranFor(t, b, "open-meet")
	if b.graph.automation("open-meet").pastRate() == nil || outcomes[runstatus.OutcomeSuccess] > 1 || outcomes[runstatus.OutcomeMissed] > 30 || outcomes[runstatus.OutcomeStopped] != MostWait {
		t.Fatalf("one burst left %v", outcomes)
	}
	if last := b.graph.automation("open-meet").lastRun(); !strings.Contains(last.Reason, "it was paused while it waited for its turn, as it was due to run ") {
		t.Fatalf("why it didn't run: %s", last.Reason)
	}
}

func TestPausingAStreamLeavesARoutineQueuedBehindItsWork(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "inbox", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: inbox}\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	x := writePrompt(t, a, "standup", "autonomator.schedule: \"0 9 * * *\"\nautonomator.staleness: 1h\nautonomator.outcome: {done: It is done, nothingToDo: []}\n")
	if err := a.TrustNow(x.Name()); err != nil {
		t.Fatal(err)
	}
	p := listen(t, a)
	p.prints("inbox", []occurrence.Observed{{ID: "1", Type: "email.received", At: time.Now(), Stream: "inbox"}})
	<-m.started
	must(t, p.disp.Take(t.Context(), waitsInLine(a, occurrence.At("standup", occurrence.OnEvent, time.Now()))))
	if _, err := asked(a).SetEnabled(Streams, "inbox", false); err != nil {
		t.Fatal(err)
	}
	p.runner.End("inbox")
	close(m.gate)
	p.sequencer.Going.Wait()
	runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "standup"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeSuccess {
		t.Fatalf("the routine queued behind the stream's work: %+v", runs)
	}
}

func TestWaitingForItsTurnAtShutdownIsMissed(t *testing.T) {
	a := testApp(t)
	photosApp(t, a)
	trustedProgram(t, a, "standup", "needs: [photos]\n", "true\n")
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- a.Daemon(ctx, nil) }()
	waitUntil(t, "the daemon's first pass", func() bool { return statusHook(a, "standup") != nil })
	if err := a.graph.writer.apply(&appsClaimed{by: newAutomation("backup"), hold: []*ExternalApp{a.graph.externalApp("photos")}}); err != nil {
		t.Fatal(err)
	}
	ran := byDaemon(a, "standup", false)
	waitUntil(t, "standup waiting for its turn", func() bool { r := lastRunOf(a, "standup"); return r != nil && r.Outcome == runstatus.OutcomeQueued })
	stop()
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if err := <-ran; err == nil {
		t.Fatal("it ran")
	}
	runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "standup"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeMissed || !strings.Contains(runs[0].Reason, "before its turn") {
		t.Fatalf("runs %+v", runs)
	}
}

func TestARunWaitingWhoseFileIsDeletedIsRecordedAsNotRun(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "first", "")
	writePrompt(t, a, "second", "")
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	p := listen(t, a)
	askedToRun(a, "first")
	<-m.started
	askedToRun(a, "second")
	waitOutcome(t, a, "second", runstatus.OutcomeQueued)
	if err := os.Remove(promptPath(a.Layout, "second", "Go.\n")); err != nil {
		t.Fatal(err)
	}
	loaded(a)
	close(m.gate)
	p.sequencer.Going.Wait()
	runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "second"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeStopped || !strings.Contains(runs[0].Reason, "no longer installed") {
		t.Fatalf("runs %+v", runs)
	}
}

func TestStoppingARunWaitingForItsTurn(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "first", "")
	writePrompt(t, a, "second", "")
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	p := listen(t, a)
	defer close(m.gate)
	askedToRun(a, "first")
	<-m.started
	askedToRun(a, "second")
	waitOutcome(t, a, "second", runstatus.OutcomeQueued)
	if out, err := p.stopAsked(context.Background(), "second"); err != nil || out.Outcome != runstatus.OutcomeStopped || !strings.Contains(out.Reason, "while waiting for its turn") {
		t.Fatalf("stopped: %+v %v", out, err)
	}
	if p.disp.Busy("second") {
		t.Fatal("still queued after being stopped")
	}
	if _, err := p.stopAsked(context.Background(), "second"); err == nil {
		t.Fatal("stopped what isn't running")
	}
}

func submit(p *pipeline, name string, evs ...occurrence.Observed) {
	takesIn(p.a, name, evs...)
	p.sequencer.Going.Wait()
}

type fakeModel struct {
	gate, started chan struct{}
	mu            sync.Mutex
	jobs          []llm.Job
	wrong         string
	calls         string
	costs         float64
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
		if f.calls != "" && strings.HasSuffix(tool.Name, f.calls) {
			_, _ = tool.Call(ctx, nil)
		}
	}
	for _, tool := range j.Tools {
		if tool.Name == llm.OutcomeTool {
			_, _ = tool.Call(ctx, map[string]any{"outcome": "done"})
		}
	}
	return &llm.Output{Text: "ok", CostUSD: f.costs}, nil
}

type modelBackend struct {
	llm.Backend
	m llm.Runner
}

func (b *modelBackend) New() (llm.Runner, error) { return b.m, nil }
func (b *modelBackend) Ready() (said.Text, string) {
	if f, ok := b.m.(*fakeModel); ok && f.wrong != "" {
		return said.T(f.wrong), ""
	}
	return said.Text{}, ""
}
func (*modelBackend) PlanUsage(context.Context) ([]usage.Limit, error) {
	return nil, usage.Unreadable("no plan in tests")
}

func useModel(t *testing.T, a *App, m llm.Runner) {
	t.Cleanup(registry.ReplaceForTests(claudecode.Name, func(e llm.Env) llm.Backend {
		return &modelBackend{Backend: claudecode.New(e), m: m}
	}))
	choosesByHand(t, a, "claude-code")
	providerChecked(t, a)
}

func choosesByHand(t *testing.T, a *App, backend string) {
	t.Helper()
	if err := errors.Join(providers.Write(a.Layout.Providers(), backend, nil), a.graph.settle(t.Context())); err != nil {
		t.Fatal(err)
	}
}

func takesTheProviderAway(t *testing.T, a *App) {
	t.Helper()
	config := settings.Store{Path: a.Layout.Config()}
	if err := errors.Join(os.RemoveAll(a.Layout.Providers()), config.Set("llm.needs-provider", "false"),
		a.graph.settle(t.Context())); err != nil {
		t.Fatal(err)
	}
}

func jobsSayWhatFor(t *testing.T, a *App) (isFor func(events ...int)) {
	return func(events ...int) {
		t.Helper()
		var each []int
		a.graph.state.Between(func() {
			for _, j := range a.graph.disp.Jobs() {
				each = append(each, len(jobFacts(j).Events))
			}
		})
		if !slices.Equal(each, events) {
			t.Errorf("its jobs say they're for %v events, and are for %v", each, events)
		}
	}
}

func TestBatching(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "inbox", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: inbox}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo. {{> memories}}\n", "")
	p := listen(t, a)
	ev := func(id string) occurrence.Observed {
		return occurrence.Observed{ID: id, Type: "email.received", At: time.Now(), Stream: "inbox"}
	}
	p.prints("inbox", []occurrence.Observed{ev("1")})
	<-m.started
	p.prints("inbox", []occurrence.Observed{ev("2")})
	p.prints("inbox", []occurrence.Observed{ev("3"), ev("4")})
	isFor := jobsSayWhatFor(t, a)
	isFor(1, 3)
	close(m.gate)
	p.sequencer.Going.Wait()
	isFor(1, 3)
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

func TestWhatABatchTakesAlongHasNoJobOfItsOwn(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "inbox", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: inbox}\nautonomator.batch: true\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	setEnabled(t, a, "triage", true)
	p, now := listen(t, a), time.Now()
	isFor := jobsSayWhatFor(t, a)
	must(t, a.graph.writer.apply(&changeOf[*clockStream]{a.graph.clock(), func(w state.Write, n *clockStream) error { return n.woke.Holds(w, now.Add(2*time.Second-WakeSettle)) }}))
	p.prints("inbox", []occurrence.Observed{event("1", "email.received", now)})
	waitUntil(t, "its run waits, as the computer just woke", func() bool { return len(a.graph.disp.Shown("triage")) == 1 })
	second := event("2", "email.received", now)
	p.prints("inbox", []occurrence.Observed{second})
	<-m.started
	isFor(2)
	late := a.graph.automation("triage").jobFor(occurrence.Of("triage", occurrence.OnEvent, from("inbox", []occurrence.Observed{second})...), nil)
	late.Work.(*automationRun).missed = true
	must(t, a.graph.disp.Take(t.Context(), *late))
	isFor(2)
	close(m.gate)
	p.sequencer.Going.Wait()
	isFor(2)
}

func TestMissedScheduledRunRecordedOnce(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "standup", "autonomator.schedule: \"20 9 * * *\"\n")
	p := pipelineOf(t, a)
	tick := ticksOn(t, p)
	morning := time.Date(2026, 11, 18, 9, 0, 0, 0, time.Local)
	tick(morning)
	tick(morning.Add(3 * time.Hour))
	p.sequencer.Going.Wait()
	a = a.reloaded(t)
	tick = ticksOn(t, pipelineOf(t, a))
	tick(morning.Add(3*time.Hour + time.Minute))
	runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "standup"})
	if len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeMissed || !runs[0].StartedAt.Equal(morning.Add(20*time.Minute)) {
		t.Fatalf("runs %+v", runs)
	}
}

func TestATimeThatComesWhileItRunsStartsAsTheRunEnds(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\nstaleness: 2h\n", "echo ran >> ran\n"+untilExists("go"))
	setEnabled(t, a, "sheet", true)
	ran := func() int {
		b, _ := os.ReadFile(filepath.Join(a.Layout.ProgramData("sheet"), "ran"))
		return strings.Count(string(b), "ran")
	}
	hour := time.Now().Truncate(time.Hour)
	tick := ticksOn(t, pipelineOf(t, a))
	tick(hour.Add(-70 * time.Minute))
	tick(hour.Add(-59 * time.Minute))
	waitUntil(t, "the first run", func() bool { return ran() == 1 })
	tick(hour.Add(time.Second))
	if ran() != 1 {
		t.Fatal("it ran twice at once")
	}
	writeFile(t, filepath.Join(a.Layout.ProgramData("sheet"), "go"), "")
	waitUntil(t, "the one that came due meanwhile", func() bool { return ran() == 2 })
}

func TestEventsReachRoutines(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5s\n", `
echo '{"id":"e1","type":"meeting.started","data":{"title":"Standup"}}'
echo "{\"id\":\"given-$PA_STREAM-$PA_CURSOR\",\"type\":\"meeting.started\"}"
echo '{"cursor":"c1"}'
`)
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook+"staleness: 2m\n", "cat >> got.jsonl\n")
	hear(listen(t, a), "cal", event("h1", "meeting.started", time.Now()), event("other", "meeting.ended", time.Now()), event("old", "meeting.started", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)))
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"h1"}) {
		t.Fatalf("heard: %v", got)
	}
	runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "open-meet"})
	if !slices.ContainsFunc(runs, func(r history.Summary) bool {
		return r.Outcome == runstatus.OutcomeSuccess && r.Origin == occurrence.OnEvent
	}) {
		t.Fatalf("runs %+v", runs)
	}
	poll := func(want int) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		p := pipelineOf(t, a)
		loaded(a)
		if err := a.graph.runStreams(ctx, p.runner); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the poll's events", func() bool { return len(gotEvents(a, "open-meet")) == want })
		cancel()
		p.stop()
	}
	poll(3)
	a = a.reloaded(t)
	if got := a.graph.streamLog("cal").Cursor(); got != "c1" {
		t.Fatalf("after a restart it reads from %q", got)
	}
	poll(4)
	if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"h1", "e1", "given-cal-", "given-cal-c1"}) {
		t.Fatalf("polled: %v", got)
	}
}

func TestWhatEventRunsRecord(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
	e := listen(t, a)
	old := occurrence.Observed{ID: "1", Type: "meeting.started", At: time.Now().Add(-2 * time.Hour), Stream: "cal"}
	hear(e, "cal", old)
	submit(e, "gone", occurrence.Observed{ID: "2", Type: "meeting.started", At: time.Now(), Stream: "cal"})
	submit(e, "gone", old)
	runs, _ := history.List(a.Layout.History(), history.Filter{})
	if len(runs) != 0 {
		t.Fatalf("an event too old as it came, or for a hook that isn't there, is recorded: %+v", runs)
	}
}

func TestPausingDropsWaitingEventsAndStoppingOrPausingTheirStreamKeepsThem(t *testing.T) {
	for _, how := range []string{"hook", "stream", "shutdown"} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			w := addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n"+untilExists("go"))
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			p := begun(t, newPipeline(ctx, a))
			loaded(a)
			p.prints("cal", []occurrence.Observed{event("1", "meeting.started", time.Now())})
			waitUntil(t, "the first run", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
			p.prints("cal", []occurrence.Observed{event("2", "meeting.started", time.Now()), event("3", "meeting.started", time.Now())})
			x := Installation(&streamDefinition{Definition: w})
			switch how {
			case "shutdown":
				stop()
			case "hook":
				x, _ = a.InstalledAutomation("open-meet")
				fallthrough
			default:
				if _, err := asked(a).SetEnabled(x.Store(), x.Name(), false); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(a.Layout.ProgramData("open-meet"), "go"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			p.sequencer.Going.Wait()
			if got := gotEvents(a, "open-meet"); !slices.Equal(got, []string{"1"}) || a.graph.runsOrWillRun("open-meet") {
				t.Fatalf("ran after the %s: %v", how, got)
			}
			waits := 0
			if how != "hook" {
				waits = 2
			}
			if left := a.graph.automation("open-meet").waits(); len(left) != waits {
				t.Fatalf("after the %s, what still waits: %+v", how, left)
			}
		})
	}
}

func TestAnEventItsStreamPrintedIsHeardThoughTheStreamStopsWhileItWaits(t *testing.T) {
	for _, how := range []string{"its stream ends", "the daemon stops"} {
		t.Run(how, func(t *testing.T) {
			a := testApp(t)
			addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
			addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n")
			ctx, stop := context.WithCancel(context.Background())
			p := newPipeline(ctx, a)
			t.Cleanup(func() { stop(); p.stop() })
			keeper, hangs, kept := Hook(a.graph.theApp().keeper), atomic.Bool{}, make(chan struct{})
			free := sync.OnceFunc(func() { close(kept) })
			t.Cleanup(free)
			p.sequencer.Stands = func(h sequencer.Hook) bool {
				if h.Name() == keeper.Name() && hangs.Swap(false) {
					<-kept
				}
				return a.graph.stands(h)
			}
			begun(t, p)
			p.sequencer.Going.Wait()
			hangs.Store(true)
			p.a.graph.asksFor(t.Context(), keeper)
			waitUntil(t, "its subscribers being kept", func() bool { return !hangs.Load() })
			p.runner.Start(outside.Run{Stream: "cal", Open: func() (outside.Source, error) {
				return func(ctx context.Context, _ func(sequencer.Event)) error {
					a.graph.hasRead("cal", streams.Read{At: time.Now(), Events: []occurrence.Observed{event("1", "meeting.started", time.Now())}})
					<-ctx.Done()
					return nil
				}, nil
			}})
			waitUntil(t, "the event in its stream's log", func() bool { return a.graph.streamLog("cal").LastEventAt() != nil })
			if how == "its stream ends" {
				p.runner.End("cal")
				free()
				waitUntil(t, "the event", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
				return
			}
			stop()
			stopped := make(chan struct{})
			go func() { p.runner.Stop(); close(stopped) }()
			select {
			case <-stopped:
			case <-time.After(5 * time.Second):
				t.Fatal("a controller that hangs holds the stop back")
			}
			free()
			p.stop()
			a.graph.saysWhatTheStopCut()
			if run := lastRunOf(a, "open-meet"); run == nil || run.Outcome != runstatus.OutcomeStopped || run.Reason != cutByTheStop {
				t.Fatalf("recorded as %+v", run)
			}
		})
	}
}

func TestARunThatNeverGetsItsTurnIsntLeftQueued(t *testing.T) {
	const batches = "---\nautonomator.on: {stream: inbox}\nautonomator.batch: true\nautonomator.staleness: 1s\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n"
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{})}
	useModel(t, a, m)
	addStream(t, a, "inbox", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "single", "single.prompt", strings.Replace(batches, "autonomator.batch: true\n", "", 1), "")
	addOnEvents(t, a, "batch", "batch.prompt", batches, "")
	writePrompt(t, a, "first", "")
	p := listen(t, a)
	askedToRun(a, "first")
	<-m.started
	came := func(id string) {
		p.prints("inbox", []occurrence.Observed{{ID: id, Type: "email.received", At: time.Now(), Stream: "inbox"}})
	}
	came("1")
	waitOutcome(t, a, "single", runstatus.OutcomeQueued)
	waitOutcome(t, a, "batch", runstatus.OutcomeQueued)
	came("2")
	time.Sleep(1100 * time.Millisecond)
	came("3")
	close(m.gate)
	p.sequencer.Going.Wait()
	for _, name := range []string{"single", "batch"} {
		for _, r := range ok(history.List(a.Layout.History(), history.Filter{Hook: name}))(t) {
			if r.Outcome == runstatus.OutcomeQueued {
				t.Errorf("%s is left queued for %s", name, r.Occurrence)
			}
		}
	}
}

func TestSayingARunWaitsAfterItRanLeavesItAsItRan(t *testing.T) {
	a := testApp(t)
	answers := make(chan struct{})
	close(answers)
	useModel(t, a, &fakeModel{gate: answers})
	addStream(t, a, "inbox", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: inbox}\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
	p := listen(t, a)
	j := waitsInLine(a, occurrence.Of("triage", occurrence.OnEvent, occurrence.Observed{ID: "1", Type: "email.received", At: time.Now(), Stream: "inbox"}))
	must(t, p.disp.Take(t.Context(), j))
	p.sequencer.Going.Wait()
	p.disp.Applies(t.Context(), func() dispatch.Change { return dispatch.Change{Waits: j.Work, Since: time.Now()} })
	if runs := ok(history.List(a.Layout.History(), history.Filter{Hook: "triage"}))(t); len(runs) != 1 || runs[0].Outcome != runstatus.OutcomeSuccess {
		t.Fatalf("it's left as %+v", runs)
	}
}

func TestAnEventOfOneThatLostItsTrustIsDroppedWheneverItLostIt(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "open-meet", "routine.yaml", recordingHook, "cat >> got.jsonl\n"+untilExists("go"))
	p, n := listen(t, a), a.graph.automation("open-meet")
	came := func(id string) {
		p.prints("cal", []occurrence.Observed{event(id, "meeting.started", time.Now())})
	}
	came("1")
	waitUntil(t, "the first run", func() bool { return len(gotEvents(a, "open-meet")) == 1 })
	came("2")
	if err := a.graph.writer.apply(&changeOf[*automation]{n, func(w state.Write, n *automation) error { n.trusted.Store(w, nil); return nil }}); err != nil {
		t.Fatal(err)
	}
	came("3")
	writeFile(t, filepath.Join(a.Layout.ProgramData("open-meet"), "go"), "")
	p.sequencer.Going.Wait()
	ticksOn(t, p)(time.Now())
	must(t, decidedNow(a, n.history(), n.history().turnsAwayWhatWontRun))
	if runs := ok(history.List(a.Layout.History(), history.Filter{Hook: "open-meet"}))(t); len(runs) != 2 || runs[0].Outcome != runstatus.OutcomeStopped || len(gotEvents(a, "open-meet")) != 1 {
		t.Fatalf("runs %+v", runs)
	}
}

func TestStaleEventIsAGapOnce(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n")
	addOnEvents(t, a, "notes", "routine.yaml", recordingHook+"each-run: stands-alone\nstaleness: 1m\n", "cat >> got.jsonl\n")
	x, err := a.InstalledAutomation("notes")
	if err != nil {
		t.Fatal(err)
	}
	wasOnSince(t, a, "notes", now.AddDate(0, 0, -2))
	old := occurrence.Observed{ID: "m0", Type: "meeting.started", Stream: "cal", At: now.Add(-30 * time.Hour)}
	recordRun(a, occurrence.Of("notes", occurrence.OnEvent, old), runstatus.Run{StartedAt: old.At, Outcome: runstatus.OutcomeSuccess})
	hear(listen(t, a), "cal", event("m1", "meeting.started", now.Add(-time.Hour)), old)
	gaps, err := asked(a).Gaps(x.Name(), time.Now())
	if err != nil || len(gaps) != 1 || gaps[0].Occurrence != "cal:m1" || gaps[0].Outcome != runstatus.OutcomeMissed {
		t.Fatalf("gaps: %+v %v", gaps, err)
	}
	rec, err := asked(a).RunEntry(gaps[0].Run)
	if err != nil || len(rec.Events) != 1 || rec.Events[0].ID != "m1" {
		t.Fatalf("its event isn't kept: %+v %v", rec, err)
	}
	if runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "notes"}); len(runs) != 2 || len(gotEvents(a, "notes")) != 0 {
		t.Fatalf("an event with a record already was recorded again, or a stale one ran: %+v", runs)
	}
}

func TestGapsOnEventsFromWhenItStandsAlone(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "notes", "hook.yaml", recordingHook, "cat >/dev/null")
	x, err := a.InstalledAutomation("notes")
	if err != nil {
		t.Fatal(err)
	}
	failed := func(id string, at time.Time) {
		ev := occurrence.Observed{ID: id, Type: "meeting.started", Stream: "cal", At: at}
		recordRun(a, occurrence.Of("notes", occurrence.OnEvent, ev), runstatus.Run{StartedAt: at, Outcome: runstatus.OutcomeFailed})
	}
	now := time.Now()
	failed("m1", now.Add(-3*time.Hour))
	if _, err := asked(a).SetSetting(x.Key("each-run"), "stands-alone"); err != nil {
		t.Fatal(err)
	}
	failed("m2", now.Add(-time.Hour))
	if gaps, err := asked(a).Gaps(x.Name(), now); err != nil || len(gaps) != 1 || gaps[0].Occurrence != "cal:m2" {
		t.Fatalf("gaps: %+v %v", gaps, err)
	}
}

func TestGapsFollowedLiveAreTheGapsReadAgain(t *testing.T) {
	a := testApp(t)
	day := time.Now().AddDate(0, 0, -1)
	at := func(h int) time.Time { return time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, time.Local) }
	sheet := writePrompt(t, a, "sheet", "autonomator.schedule: \"0 * * * *\"\nautonomator.staleness: 10m\nautonomator.each-run: stands-alone\n")
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\ninterval: 5m\n", "true\n")
	addOnEvents(t, a, "notes", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: cal}\neach-run: stands-alone\n", "true\n")
	notes, err := a.InstalledAutomation("notes")
	if err != nil {
		t.Fatal(err)
	}
	missedAt(t, a, "sheet", at(9), at(10), at(11), at(12))
	recordRun(a, occurrence.At("sheet", occurrence.OnEvent, at(10)), runstatus.Run{StartedAt: at(10).Add(time.Minute), Outcome: runstatus.OutcomeFailed})
	for id, origin := range map[string]string{"m1": occurrence.Manual, "m2": occurrence.OnEvent} {
		ev := occurrence.Observed{ID: id, Type: "meeting", Stream: "cal", At: at(10)}
		recordRun(a, occurrence.Of("notes", origin, ev), runstatus.Run{StartedAt: at(10).Add(time.Minute), Outcome: runstatus.OutcomeFailed})
	}
	now := at(12).Add(30 * time.Minute)
	gapsNow := func() string {
		var out []string
		for _, x := range []*automationDefinition{sheet, notes} {
			gaps, err := asked(a).Gaps(x.Name(), now)
			if err != nil {
				t.Fatal(err)
			}
			for _, g := range gaps {
				out = append(out, g.Occurrence+"/"+string(g.Outcome))
			}
		}
		return strings.Join(out, " ")
	}
	live := gapsNow()
	if want := occurrence.Key(at(9)) + "/missed " + occurrence.Key(at(10)) + "/failed " + occurrence.Key(at(11)) + "/missed " + occurrence.Key(at(12)) + "/missed cal:m2/failed"; live != want {
		t.Fatalf("live: %s\nwant: %s", live, want)
	}
	a = a.reloaded(t)
	if kept := gapsNow(); kept != live {
		t.Fatalf("kept: %s\nlive: %s", kept, live)
	}
}

func TestABusySensorStillHearsOfEachFileThatChanged(t *testing.T) {
	a := testApp(t)
	busy, free := make(chan struct{}), make(chan struct{})
	var heard []string
	a.graph.sensor(a.graph.dataFolder(), does("takes files in"), func(_ context.Context, _ *App, by sequencer.Fired) (ownChange[*dataFolder], error) {
		for _, is := range watchingMyFiles.In(by) {
			heard = append(heard, is.Paths...)
		}
		if len(heard) == 1 {
			close(busy)
			<-free
		}
		return nil, nil
	}, onStream(watchingMyFiles))
	a.graph.listensToItsNewHooks(a.graph.dataFolder())
	p := pipelineOf(t, a)
	changed := func(file string) {
		tells(p, watchingMyFiles, watch.Changed{Paths: []string{file}})
	}
	changed("a")
	<-busy
	want := []string{"a"}
	for i := range 2 * occurrence.MaxBatch {
		want = append(want, strconv.Itoa(i))
		changed(strconv.Itoa(i))
	}
	close(free)
	p.sequencer.Going.Wait()
	if !slices.Equal(heard, want) {
		t.Fatalf("heard %d of %d: %q", len(heard), len(want), heard)
	}
}

func TestATimeComesDueOnceTheClockHasGoneBackToBeforeIt(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "hourly", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\nstaleness: 200h\n", "true\n")
	setEnabled(t, a, "hourly", true)
	tick, due := ticksOf(t, a), time.Now().Truncate(time.Hour).Add(-time.Hour)
	for _, at := range []time.Duration{30 * time.Minute, -15 * time.Second, time.Millisecond} {
		tick(due.Add(at))
	}
	if runs := timesOf(t, a, "hourly"); len(runs) != 1 {
		t.Fatalf("ran %q", runs)
	}
}

func TestATimeOwedAsTheClockIsSetBackRunsOnceTheClockGetsThereAgain(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "hourly", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\nstaleness: 200h\n", "true\n")
	setEnabled(t, a, "hourly", true)
	tick, due := ticksOf(t, a), time.Now().Truncate(time.Hour).Add(-time.Hour)
	a.graph.automation("hourly").isAsOf(a, due)
	for _, c := range []struct {
		at  time.Duration
		ran int
	}{{-30 * time.Minute, 0}, {-15 * time.Second, 0}, {time.Millisecond, 1}, {30 * time.Second, 1}} {
		tick(due.Add(c.at))
		if runs := timesOf(t, a, "hourly"); len(runs) != c.ran {
			t.Fatalf("%s from its time: ran %q", c.at, runs)
		}
	}
}

func TestARunWhoseAppIsBeingOpenedShowsAsQueuedAndCanBeStopped(t *testing.T) {
	for what, comes := range map[string]func(a *App) occurrence.Actual{
		"by hand": func(*App) occurrence.Actual { return occurrence.At("sheet", occurrence.Manual, time.Now()) },
		"due": func(a *App) occurrence.Actual {
			return waitsInLine(a, occurrence.Of("sheet", occurrence.OnEvent, event("1", "meeting.started", time.Now()))).Why
		},
	} {
		t.Run(what, func(t *testing.T) {
			a, in := testApp(t), t.TempDir()
			open, slowly, opening, goOn := filepath.Join(in, "open"), filepath.Join(in, "slowly"), filepath.Join(in, "opening"), filepath.Join(in, "go")
			addApp(t, a, "slow", "[ -e '"+open+"' ]\n", "[ ! -e '"+slowly+"' ] || { touch '"+opening+"'\n"+untilExists(goOn)+"}\ntouch '"+open+"'\n", true)
			addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nneeds: [slow]\n", "echo >> ran\n")
			p, n := pipelineOf(t, a), a.graph.automation("sheet")
			t.Cleanup(func() { writeFile(t, goOn, "") })
			writeFile(t, slowly, "")
			must(t, os.RemoveAll(open))
			why := comes(a)
			_ = p.disp.Take(t.Context(), *n.jobFor(why, newRunAsk(t.Context(), why, false, "", io.Discard)))
			waitUntil(t, "its app is being opened", func() bool { _, err := os.Stat(opening); return err == nil })
			if last := n.lastRun(); last == nil || last.Outcome != runstatus.OutcomeQueued {
				t.Fatalf("while its app is being opened: %+v", last)
			}
			if out, err := p.stopAsked(t.Context(), "sheet"); err != nil || out.Outcome != runstatus.OutcomeStopped {
				t.Fatalf("stopped: %+v %v", out, err)
			}
			if last := n.lastRun(); last == nil || last.Outcome != runstatus.OutcomeStopped || len(n.itsJobs()) > 0 {
				t.Fatalf("once stopped: %+v", last)
			}
			if _, err := os.Stat(filepath.Join(a.Layout.ProgramData("sheet"), "ran")); err == nil {
				t.Fatal("it ran")
			}
		})
	}
}

func TestARunByHandThatHasWhatItNeedsLookedAtFirstShowsAsQueuedAndCanBeStopped(t *testing.T) {
	a, in := testApp(t), t.TempDir()
	slowly, looking, goOn := filepath.Join(in, "slowly"), filepath.Join(in, "looking"), filepath.Join(in, "go")
	addApp(t, a, "slow", "[ ! -e '"+slowly+"' ] || { touch '"+looking+"'\n"+untilExists(goOn)+"}\n", "true\n", true)
	writeFile(t, filepath.Join(in, datasets.File), "version: 1\nfiles: {day: {path: '*.json', keep: forever, schema: {type: object}}}\n")
	ok(ownOf(a).Add(t.Context(), Datasets, "days", filepath.Join(in, datasets.File), false))(t)
	worked(t, ownOf(a).trustOne(Datasets, "days"))
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nneeds: [slow]\ndatasets: [days]\n", "true\n")
	p, n := pipelineOf(t, a), a.graph.automation("sheet")
	t.Cleanup(func() { writeFile(t, goOn, "") })
	if n.isReady() {
		t.Fatal("its dataset was looked through already, so nothing is looked at first")
	}
	writeFile(t, slowly, "")
	asked := make(chan error, 1)
	go func() {
		_, err := p.runAsked(t.Context(), RunAsked{Name: "sheet", Detach: true}, io.Discard)
		asked <- err
	}()
	waitUntil(t, "its app is being looked at", func() bool { _, err := os.Stat(looking); return err == nil })
	if last := n.lastRun(); last == nil || last.Outcome != runstatus.OutcomeQueued {
		t.Fatalf("while its app is being looked at: %+v", last)
	}
	if out, err := p.stopAsked(t.Context(), "sheet"); err != nil || out.Outcome != runstatus.OutcomeStopped {
		t.Fatalf("stopped: %+v %v", out, err)
	}
	if err := <-asked; !errors.Is(err, ErrStopped) {
		t.Fatalf("whoever asked for it is told %v", err)
	}
}

func TestAPollThatHangsIsToldThoughTheFileOfItsStreamNoLongerLoads(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: poll\n", "true\n")
	n, _ := a.graph.at(Streams, "cal").(*Stream)
	hangs := "poll stream cal"
	must(t, a.graph.writer.apply(&changeOf[*Stream]{n, func(w state.Write, n *Stream) error { return n.stuck.Holds(w, stuckHooks{hangs: 2 * time.Minute}) }}))
	writeFile(t, Streams.file(a.Layout, "cal"), "mode: [")
	told(t, a)
	if said := fmt.Sprint(verdictNow(n).Problems); !strings.Contains(said, "began to "+hangs+" more than 2m ago") {
		t.Errorf("it says %s", said)
	}
	for h := range n.itsHooks {
		if h.AtMost() <= 0 {
			t.Errorf("it may %s for ever", h.Name())
		}
	}
}

func TestARunStoppedWhileItsAppIsBeingOpenedEndsForWhoeverAskedForItToo(t *testing.T) {
	a, started := testApp(t), filepath.Join(t.TempDir(), "started")
	addApp(t, a, "shut", "exit 1\n", "touch '"+started+"'\n", true)
	addOnEvents(t, a, "sheet", "program.yaml", "executable: ./act\nwrites: false\nneeds: [shut]\n", "true\n")
	p := pipelineOf(t, a)
	asked := make(chan error, 1)
	go func() {
		_, err := p.runAsked(t.Context(), RunAsked{Name: "sheet"}, io.Discard)
		asked <- err
	}()
	waitUntil(t, "its app is being opened", func() bool { _, err := os.Stat(started); return err == nil })
	ok(p.stopAsked(t.Context(), "sheet"))(t)
	stopped := time.Now()
	select {
	case err := <-asked:
		if !errors.Is(err, ErrStopped) {
			t.Errorf("whoever asked for it is told %v", err)
		}
	case <-time.After(appWait / 2):
		t.Errorf("it still waits %s after the stop", time.Since(stopped))
	}
}
