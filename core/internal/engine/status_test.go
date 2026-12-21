//go:build unix

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func TestAProblemLivesOnTheBrokenThingAndPassesUpThroughWhatIsOn(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [cal-app]\n", "true\n")
	addOnEvents(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	addOnEvents(t, a, "digest", "hook.yaml", recordingHook, "true\n")
	below := func(of func(top statustree.Node) statustree.Node) []problem.Problem {
		t.Helper()
		b := a.reloaded(t)
		whole, _ := b.graph.tops()
		return slices.DeleteFunc(statustree.ProblemsBelow(of(whole)), func(p problem.Problem) bool { return (p.On.(statustree.Node)).Key() != "app:cal-app" })
	}
	top := func(n statustree.Node) statustree.Node { return n }
	hook := func(name string) func(statustree.Node) statustree.Node {
		return func(top statustree.Node) statustree.Node {
			below := top.Below()
			return below[slices.IndexFunc(below, func(n statustree.Node) bool { return n.Name() == name })]
		}
	}

	if ps := below(top); len(ps) != 1 || ps[0].What.String() != "the app cal-app isn't installed" || ps[0].Severity != problem.Error {
		t.Fatalf("two automations on one missing app: %+v", ps)
	}
	if len(below(hook("brief"))) != 1 || len(below(hook("digest"))) != 1 {
		t.Fatal("an automation doesn't see that what it needs is broken")
	}

	for _, name := range []string{"brief", "digest"} {
		x, _ := a.InstalledAutomation(name)
		if err := a.SetEnabled(x, false); err != nil {
			t.Fatal(err)
		}
	}
	if ps := below(top); len(ps) != 0 {
		t.Fatalf("paused automations passed their app's problem up: %+v", ps)
	}
	if len(below(hook("brief"))) != 1 {
		t.Fatal("a paused automation lost sight of its own branch")
	}
}

func TestASensorThatCouldntAskIsAttentionUntilItCan(t *testing.T) {
	store := &failingSecrets{Store: secrets.NewMemory()}
	a, err := Load(filepath.Join(t.TempDir(), "config.yaml"), store)
	if err != nil {
		t.Fatal(err)
	}
	withGraph(a)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\nsecrets:\n  - name: token\n", "true\n")
	setEnabled(t, a, "backup", true)
	store.failing = true
	live := gatheringGraph()
	reasons := func(b *App) []string {
		t.Helper()
		s := judgedOn(t, b, live, time.Now())
		var out []string
		for _, r := range s.Reasons {
			out = append(out, string(r.Health)+": "+r.Text)
		}
		return out
	}
	couldnt := "backup: a secret can't be read: secrets.json.lock is a directory"
	toldCouldnt := func(got []string) bool {
		return slices.ContainsFunc(got, func(r string) bool {
			return strings.HasPrefix(r, "attention: can't check sign-ins: ") && strings.Contains(r, couldnt)
		})
	}
	reasons(a.reloaded(t))
	gather(live, "sign-ins")
	if got := reasons(a.reloaded(t)); !toldCouldnt(got) || slices.ContainsFunc(got, func(r string) bool { return strings.Contains(r, "isn't signed in") }) {
		t.Fatalf("couldn't ask: %q", got)
	}
	store.failing = false
	b := a.reloaded(t)
	reasons(b)
	gather(live, "sign-ins")
	if got := reasons(b); toldCouldnt(got) || !slices.Contains(got, "error: backup isn't signed in") {
		t.Fatalf("asked again: %q", got)
	}
}

func TestAServerThatCantBeReachedIsRedOnItsPlugin(t *testing.T) {
	a := permApp(t, "mcpServers:\n  cal:\n    command: /bin/false\n")
	writePrompt(t, a, "agenda", "autonomator.servers: [cal]\nschedule: \"0 9 * * *\"\n")
	setEnabled(t, a, "agenda", true)
	live := gatheringGraph()
	b := a.reloaded(t)
	judgedOn(t, b, live, time.Now())
	gather(live, "MCP servers")
	s := judgedOn(t, b, live, time.Now())
	if !slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool {
		return r.Health == runstatus.HealthError && strings.HasPrefix(r.Text, "the plugin cal can't be reached: ")
	}) {
		t.Fatalf("%+v", s.Reasons)
	}
	if e := s.Entry("agenda"); e.Health != runstatus.HealthError {
		t.Fatalf("the automation that needs it: %+v", e)
	}
}

func TestOverTheUsageLimitIsAttentionOnTheApp(t *testing.T) {
	was := measureUsage
	measureUsage = func(context.Context, *App) (usage.Report, error) {
		return usage.Report{Over: true, Reason: "the plan's 5-hour usage is at 95%"}, nil
	}
	t.Cleanup(func() { measureUsage = was })
	a := testApp(t)
	live := gatheringGraph()
	judgedOn(t, a, live, time.Now())
	gather(live, "plan usage")
	s := judgedOn(t, a, live, time.Now())
	if !slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool {
		return r.Health == runstatus.HealthAttention && r.Text == "scheduled runs don't start: the plan's 5-hour usage is at 95%"
	}) {
		t.Fatalf("%+v", s.Reasons)
	}
}

func TestWhatOnlyAPausedAutomationNeedsIsntToldAsRed(t *testing.T) {
	a := permApp(t, "mcpServers:\n  cal:\n    command: /bin/false\n")
	writePrompt(t, a, "agenda", "autonomator.servers: [cal]\nschedule: \"0 9 * * *\"\n")
	setEnabled(t, a, "agenda", false)
	live := gatheringGraph()
	b := a.reloaded(t)
	now := time.Now()
	judgedOn(t, b, live, now)
	gather(live, "MCP servers")
	judgedOn(t, b, live, now)
	s, err := live.status(now, StatusQuery{Detail: runstatus.DetailAll})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(s.Reasons, func(r runstatus.Reason) bool { return strings.Contains(r.Text, "cal can't be reached") }) {
		t.Fatalf("a paused automation passed its plugin's problem up: %+v", s.Reasons)
	}
	for _, n := range reporters.Told(s, nil) {
		if n.Problem != "" {
			t.Fatalf("told %q, which the status doesn't show", n.Title)
		}
	}
}

func TestAPausedAutomationIsGreyWithItsProblemsOnIt(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "nightly", "autonomator.schedule: \"0 9 * * *\"\n")
	setEnabled(t, a, "nightly", false)
	s, err := a.graph.status(time.Now(), StatusQuery{Detail: runstatus.DetailAll})
	if err != nil {
		t.Fatal(err)
	}
	n := s.Nodes[slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == "automation:nightly" })]
	if n.Health != runstatus.HealthNone || s.Entry("nightly").Health != runstatus.HealthNone || problemSaying(n.Problems, "declares no autonomator.outcome") == nil || n.Held {
		t.Fatalf("a paused automation's node: %+v", n)
	}
}

func TestAPausedStreamIsGreyAndWhatHearsItIsRed(t *testing.T) {
	a := testApp(t)
	w := addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	addOnEvents(t, a, "digest", "hook.yaml", recordingHook, "true\n")
	setEnabled(t, a, "brief", true)
	setEnabled(t, a, "digest", true)
	var toldRed, told []string
	pause := func(paused bool) *runstatus.Status {
		t.Helper()
		if err := a.SetEnabled(StreamInstallation(w), !paused); err != nil {
			t.Fatal(err)
		}
		s, err := a.graph.status(time.Now(), StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range reporters.Told(s, toldRed) {
			told = append(told, n.Title)
			if n.Problem != "" {
				toldRed = append(toldRed, n.Problem)
			} else {
				toldRed = slices.DeleteFunc(toldRed, func(key string) bool { return key == n.Recovered })
			}
		}
		return s
	}
	node := func(s *runstatus.Status, key string) runstatus.Node {
		return s.Nodes[slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == key })]
	}

	s := pause(true)
	if n := node(s, "stream:cal"); n.Health != runstatus.HealthNone || n.Held || len(n.Problems) != 0 {
		t.Fatalf("the paused stream: %+v", n)
	}
	hook := node(s, "automation:brief")
	if hook.Health != runstatus.HealthError || problemSaying(hook.Problems, "brief: its stream cal is paused") == nil || hook.Held {
		t.Fatalf("what hears it: %+v", hook)
	}
	if s.Health != runstatus.HealthError || s.Entry("brief").Health != runstatus.HealthError {
		t.Fatalf("the app and the hook's row: %s, %+v", s.Health, s.Entry("brief"))
	}
	if ok(a.graph.automationNamed("brief"))(t).assess().runs() {
		t.Fatal("a hook on a paused stream can run")
	}
	if s, err := a.graph.status(time.Now(), StatusQuery{Head: "stream:cal"}); err != nil || s.Health != runstatus.HealthNone || !s.Paused {
		t.Fatalf("the paused stream's own status: %+v %v", s, err)
	}

	s = pause(false)
	if s.Health != runstatus.HealthOK || node(s, "stream:cal").Health != runstatus.HealthOK || node(s, "automation:brief").Health != runstatus.HealthOK {
		t.Fatalf("resumed: %+v", s.Nodes)
	}
	if want := []string{"brief: its stream cal is paused", "digest: its stream cal is paused", "brief recovered", "digest recovered"}; !slices.Equal(told, want) {
		t.Fatalf("told %q, want %q", told, want)
	}
}

func TestAStreamNeverTrustedIsSetupWhilePaused(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	setEnabled(t, a, "brief", true)
	src := t.TempDir()
	writeExe(t, src, "watch", "true\n")
	if err := os.WriteFile(filepath.Join(src, streams.File), []byte("executable: ./watch\nmode: live\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeStream(a, "cal", filepath.Join(src, streams.File)); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	x, err := a.Installation(Streams, "cal")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetEnabled(x, false); err != nil {
		t.Fatal(err)
	}
	s, err := a.graph.status(time.Now(), StatusQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Setup == 0 || s.Open.Action != "show-setup" || problemSaying(s.Reasons, "the stream cal isn't trusted") == nil {
		t.Fatalf("setup lost the paused stream: %+v", s)
	}
}

func TestAStuckRunIsToldOnce(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "backup", "autonomator.schedule: \"0 9 * * *\"\nautonomator.outcome: {done: Done, nothingToDo: []}\n")
	setEnabled(t, a, "backup", true)
	recordRan(t, a, "backup", runstatus.Run{StartedAt: time.Now().Add(-3 * time.Hour), Outcome: runstatus.OutcomeRunning})
	var told []string
	for range 2 {
		s, err := a.graph.status(time.Now(), StatusQuery{Detail: runstatus.DetailAll})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range reporters.Told(s, told) {
			told = append(told, n.Problem)
		}
	}
	if !slices.Equal(told, []string{"automation:backup"}) {
		t.Fatalf("a stuck run told %q", told)
	}
}

func TestANeverStartedAutomationsRowAndTrustAreItsSetup(t *testing.T) {
	a := testApp(t)
	writeUntrusted(t, a, "notes", "autonomator.outcome: {done: Done, nothingToDo: []}\n")
	setEnabled(t, a, "notes", false)
	now := time.Now()
	recordRun(a, occurrence.At("notes", occurrence.Manual, now), runstatus.Run{StartedAt: now, Outcome: runstatus.OutcomeFailed, Reason: "fell over"})
	s := judgedStatus(t, a, now)
	e := s.Entry("notes")
	if e.Health != runstatus.HealthError || !strings.HasPrefix(e.Summary, "notes isn't trusted") {
		t.Fatalf("its row: %s, %q", e.Health, e.Summary)
	}
	review := runstatus.Target{Action: "show-run", Hook: "notes", Section: e.Section, Review: true}
	trusting := func(rs []runstatus.Reason) bool {
		return slices.ContainsFunc(rs, func(r runstatus.Reason) bool { return r.Setup && r.Target == review })
	}
	setup := ok(setupOf(a.graph))(t)
	if !trusting(s.Reasons) || !trusting(e.Problems) || !slices.ContainsFunc(setup, func(p SetupProblem) bool { return p.Target == review }) {
		t.Fatalf("its trust doesn't open its review: %+v, %+v, %+v", s.Reasons, e.Problems, setup)
	}
}

func gather(g *graph, what string) {
	for _, n := range installed[*Sensor](g) {
		if n.Name() == "check "+what {
			_ = g.runOwn(context.Background(), n, n.hook, dispatch.Due{})
		}
	}
}

func gatheringGraph() *graph {
	g := newGraph()
	g.hold(&appNode{})
	return g.sensing(Layout{}, func() <-chan struct{} { return nil })
}

func TestOnlyATickMovesValidUntil(t *testing.T) {
	a := testApp(t)
	j := newJudging(loaded(a), nil)
	first := ok(j.judge())(t)
	if was, again := ok(json.Marshal(first))(t), ok(json.Marshal(ok(j.judge())(t)))(t); !bytes.Equal(again, was) {
		t.Fatalf("judging again with nothing changed: %s, was %s", again, was)
	}
	tick := first.ValidUntil.Add(clock.TickInterval)
	ok(j.ticked(tick))(t)
	if s := ok(j.judge())(t); !s.ValidUntil.Equal(tick.Add(HeartbeatTTL)) || !s.UpdatedAt.Equal(first.UpdatedAt) {
		t.Fatalf("after a tick: %+v", s)
	}
}

func TestARoutineWhoseTimePassedWithoutTheClockIsRed(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\n", "true\n")
	setEnabled(t, a, "backup", true)
	now := time.Now()
	didnt := func() bool {
		return slices.ContainsFunc(judgedStatus(t, a, now).Reasons, func(r runstatus.Reason) bool { return strings.Contains(r.Text, "backup didn't start at") })
	}
	ticked := func(at time.Time) {
		tick(t, a, job{Name: "backup", Schedule: "0 * * * *", Enabled: true}, at)
	}
	ticked(now.Add(-time.Minute))
	if didnt() {
		t.Fatal("red while the clock keeps ticking")
	}
	ticked(now.Add(-3 * time.Hour))
	if !didnt() {
		t.Fatal("not red once the clock stopped past its time")
	}
}

func TestAnAutomationsDefinitionIsWorkedOutOnceUntilAFileChanges(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "brief", "schedule: \"0 9 * * *\"\n")
	g := loaded(a)
	n := installed[*automation](g)[0]
	first := n.def()
	if first != n.def() {
		t.Fatal("an automation's definition was worked out twice with no file changed")
	}
	a.files.Drop(a.Layout.Config())
	if first == n.def() {
		t.Fatal("a changed config kept the definition worked out from it")
	}
}

func TestOneJudgementGivesTheWholeStatusInEveryDetail(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "brief", "schedule: \"0 9 * * *\"\n")
	g := loaded(a)
	j := newJudging(g, nil)
	problems := ok(j.judge())(t)
	all := ok(j.view(StatusQuery{Detail: runstatus.DetailAll}, problems))(t)
	fresh := ok(g.status(time.Now(), StatusQuery{Detail: runstatus.DetailAll}))(t)
	if len(all.Nodes) == 0 || len(all.Nodes) != len(fresh.Nodes) || all.ValidUntil != nil {
		t.Fatalf("the judged status in all detail: %d nodes, valid until %v; asked afresh, %d nodes", len(all.Nodes), all.ValidUntil, len(fresh.Nodes))
	}
	if problems.Nodes != nil || len(problems.Entries) != len(all.Entries) || problems.ValidUntil == nil {
		t.Fatalf("the judged status's problems: %+v", problems)
	}
}
