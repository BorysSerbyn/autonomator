//go:build unix

package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func TestAProblemLivesOnTheBrokenThingAndPassesUpThroughWhatIsOn(t *testing.T) {
	a := testApp(t)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [cal-app]\n", "true\n")
	addOnEvents(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	addOnEvents(t, a, "digest", "hook.yaml", recordingHook, "true\n")
	below := func(of func(top *statustree.Status) *statustree.Status) []problem.Problem {
		t.Helper()
		whole := ok(a.reloaded(t).graph.statusNow())(t).whole.all.Status
		return slices.DeleteFunc(statustree.Reaching(of(whole)), func(p problem.Problem) bool { return (p.On.(statustree.Node)).Key() != "app:cal-app" })
	}
	top := func(s *statustree.Status) *statustree.Status { return s }
	hook := func(name string) func(*statustree.Status) *statustree.Status {
		return func(top *statustree.Status) *statustree.Status { return statustree.Find(top, automationKey+name) }
	}

	if ps := below(top); len(ps) != 1 || ps[0].What.String() != "the app cal-app isn't installed" || ps[0].Severity != problem.Error {
		t.Fatalf("two automations on one missing app: %+v", ps)
	}
	if len(below(hook("brief"))) != 1 || len(below(hook("digest"))) != 1 {
		t.Fatal("an automation doesn't see that what it needs is broken")
	}

	for _, name := range []string{"brief", "digest"} {
		x, _ := a.InstalledAutomation(name)
		if _, err := asked(a).SetEnabled(x.Store(), x.Name(), false); err != nil {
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
	a := NewApp(LayoutOf(filepath.Join(t.TempDir(), "config.yaml")), store)
	withGraph(a)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\nsecrets:\n  - name: token\n", "true\n")
	setEnabled(t, a, "backup", true)
	store.failing = true
	live := newGraph()
	reasons := func(b *App) []string {
		t.Helper()
		s := judgedOn(t, b, live, time.Now())
		var out []string
		for _, r := range s.Reaching() {
			out = append(out, string(r.Health)+": "+r.Text)
		}
		return out
	}
	toldCouldnt := func(got []string) bool {
		return slices.ContainsFunc(got, func(r string) bool {
			return r == "attention: can't check the sign-in backup: a secret can't be read: secrets.json.lock is a directory"
		})
	}
	reasons(a.reloaded(t))
	gather[*SignIn](live)
	if got := reasons(a.reloaded(t)); !toldCouldnt(got) || slices.ContainsFunc(got, func(r string) bool { return strings.Contains(r, "isn't signed in") }) {
		t.Fatalf("couldn't ask: %q", got)
	}
	store.failing = false
	b := a.reloaded(t)
	reasons(b)
	gather[*SignIn](live)
	if got := reasons(b); toldCouldnt(got) || !slices.Contains(got, "error: backup isn't signed in") {
		t.Fatalf("asked again: %q", got)
	}
}

func TestAServerThatCantBeReachedIsRedOnItsPlugin(t *testing.T) {
	a := testApp(t)
	addPlugin(t, a, "cal", "command: /bin/false\n")
	writePrompt(t, a, "agenda", "autonomator.servers: [cal]\nschedule: \"0 9 * * *\"\n")
	setEnabled(t, a, "agenda", true)
	live := newGraph()
	b := a.reloaded(t)
	judgedOn(t, b, live, time.Now())
	gather[*Plugin](live)
	s := judgedOn(t, b, live, time.Now())
	if !slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool {
		return r.Health == runstatus.HealthError && strings.HasPrefix(r.Text, "the plugin cal can't be reached: ")
	}) {
		t.Fatalf("%+v", s.Reaching())
	}
	if e := s.Row("agenda"); e.Health != runstatus.HealthError {
		t.Fatalf("the automation that needs it: %+v", e)
	}
}

func TestAServerThatAsksForASignInIsRedOnceUntilItHasOne(t *testing.T) {
	a := testApp(t)
	addPlugin(t, a, "cal", "command: /bin/false\nenv: {KEY: \"{cal-key}\"}\n")
	writePrompt(t, a, "agenda", "autonomator.servers: [cal]\nautonomator.schedule: \"0 9 * * *\"\n")
	cal := slices.Collect(all[*Plugin](loaded(a)))[0]
	asked := func() []string {
		t.Helper()
		gather[*SignIn](a.graph)
		if err := sensedNow(a, cal, cal.tryReaching); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range judgedStatus(t, a, time.Now()).Reaching() {
			if strings.Contains(r.Text, "cal ") {
				out = append(out, fmt.Sprintf("%s setup=%t %s", r.Text, r.Setup, r.Fix))
			}
		}
		return out
	}
	if got, want := asked(), []string{"the plugin cal isn't signed in setup=true autono auth login cal"}; !slices.Equal(got, want) {
		t.Fatalf("signed out: %q, want %q", got, want)
	}
	_, unmet := claimFor(needsBelow(a.graph.automation("agenda")), a.graph.automation("agenda"), true)
	if run := runOutcome(time.Now(), time.Now(), unmet); run.Outcome != runstatus.OutcomeNeedsReauth {
		t.Fatalf("a run that needs it: %+v", run)
	}
	if err := a.Plugins.Secrets.Set("cal-key", "s3cret"); err != nil {
		t.Fatal(err)
	}
	if got := asked(); len(got) != 1 || !strings.Contains(got[0], "can't be reached") {
		t.Fatalf("signed in: %q", got)
	}
}

func TestAServerThatRejectedASignInIsAskedAgainOnlyOnceItHasANewOne(t *testing.T) {
	var asked atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.Header.Get("Authorization") == "Bearer new" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	a := testApp(t)
	addPlugin(t, a, "cal", "url: "+srv.URL+"\nauth: oauth\n")
	writePrompt(t, a, "agenda", "autonomator.servers: [cal]\n")
	signIn := func(token string) {
		t.Helper()
		if err := a.Plugins.Client.Tokens.Save("cal", `{"clientId":"x","tokenUrl":"`+srv.URL+`","token":{"access_token":"`+token+`","expiry":"2099-01-01T00:00:00Z"}}`); err != nil {
			t.Fatal(err)
		}
	}
	signIn("old")
	p := pipelineOf(t, a)
	loaded(a)
	cal := slices.Collect(all[*Plugin](a.graph))[0]
	command := func() int64 {
		t.Helper()
		before := asked.Load()
		ownOf(a).asksToCheck(&backendNode{}, &SignIn{name: "cal"})
		p.disp.Wait()
		return asked.Load() - before
	}
	if err := a.graph.run(context.Background(), cal.checker); err != nil || !cal.needsSignIn() {
		t.Fatalf("%v, needs a sign-in: %t", err, cal.needsSignIn())
	}
	for range 3 {
		if n := command(); n != 0 {
			t.Fatalf("a command that has nothing to do with it asked its server %d times", n)
		}
	}
	if did, err := cal.tryReaching(context.Background(), a, dispatch.Job{}); err != nil || did != nil {
		t.Fatalf("the clock asked again at once: %v %v", did, err)
	}
	signIn("new")
	if n := command(); n == 0 || cal.needsSignIn() {
		t.Fatalf("signed in: asked its server %d times, needs a sign-in: %t", n, cal.needsSignIn())
	}
}

func TestOverTheUsageLimitIsAttentionOnTheApp(t *testing.T) {
	was := measureUsage
	measureUsage = func(context.Context, *App, usageAsked) (usage.Report, error) {
		return usage.Report{Over: true, Reason: "the plan's 5-hour usage is at 95%"}, nil
	}
	t.Cleanup(func() { measureUsage = was })
	a := testApp(t)
	live := newGraph()
	judgedOn(t, a, live, time.Now())
	_ = live.run(t.Context(), live.backend().checker)
	_ = live.run(t.Context(), live.backend().counter)
	s := judgedOn(t, a, live, time.Now())
	if !slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool {
		return r.Health == runstatus.HealthAttention && r.Text == "scheduled runs don't start: the plan's 5-hour usage is at 95%"
	}) {
		t.Fatalf("%+v", s.Reaching())
	}
}

func TestWhatOnlyAPausedAutomationNeedsIsntToldAsRed(t *testing.T) {
	a := testApp(t)
	addPlugin(t, a, "cal", "command: /bin/false\n")
	writePrompt(t, a, "agenda", "autonomator.servers: [cal]\nschedule: \"0 9 * * *\"\n")
	live := newGraph()
	b := a.reloaded(t)
	now := time.Now()
	judgedOn(t, b, live, now)
	live.automation("agenda").paused.Store(&pause{})
	gather[*Plugin](live)
	judgedOn(t, b, live, now)
	s := live.shownAt(t, now)
	if slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool { return strings.Contains(r.Text, "cal can't be reached") }) {
		t.Fatalf("a paused automation passed its plugin's problem up: %+v", s.Reaching())
	}
	for _, n := range reporters.Told(s, reporters.Memory{}) {
		if n.Red {
			t.Fatalf("told %q, which the status doesn't show", n.Title)
		}
	}
}

func TestAPausedAutomationIsGreyWithItsProblemsOnIt(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "nightly", "autonomator.schedule: \"0 9 * * *\"\n")
	setEnabled(t, a, "nightly", false)
	s := a.graph.shownAt(t, time.Now())
	n := s.Nodes[slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == "automation:nightly" })]
	if n.Status.Health != runstatus.HealthNone || s.Row("nightly").Health != runstatus.HealthNone || problemSaying(n.Problems, "declares no autonomator.outcome") == nil || s.Held[n.Key] {
		t.Fatalf("a paused automation's node: %+v", n)
	}
}

func TestAPausedStreamIsRedAndSoIsWhatHearsIt(t *testing.T) {
	a := testApp(t)
	worked(t, a.graph.begins(t.Context())(t.Context()))
	a.graph.hasHeardAll()
	w := addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	addOnEvents(t, a, "digest", "hook.yaml", recordingHook, "true\n")
	setEnabled(t, a, "brief", true)
	setEnabled(t, a, "digest", true)
	var toldRed, told []string
	pause := func(paused bool) *runstatus.Snapshot {
		t.Helper()
		if _, err := asked(a).SetEnabled(Streams, w.Name(), !paused); err != nil {
			t.Fatal(err)
		}
		s := a.graph.shownAt(t, time.Now())
		for _, n := range reporters.Told(s, remembering(toldRed...)) {
			told = append(told, n.Title)
			if n.Red {
				toldRed = append(toldRed, n.About)
			} else {
				toldRed = slices.DeleteFunc(toldRed, func(key string) bool { return key == n.About })
			}
		}
		return s
	}
	node := func(s *runstatus.Snapshot, key string) runstatus.Node {
		return s.Nodes[slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == key })]
	}

	s := pause(true)
	if n := node(s, "stream:cal"); n.Status.Health != runstatus.HealthError || s.Held[n.Key] || problemSaying(n.Problems, "the stream cal is paused") == nil {
		t.Fatalf("the paused stream: %+v", n)
	}
	if hook := node(s, "automation:brief"); hook.Status.Health != runstatus.HealthError || len(hook.Problems) != 0 || s.Held[hook.Key] {
		t.Fatalf("what hears it, red from below: %+v", hook)
	}
	if s.Head().Status.Health != runstatus.HealthError || s.Row("brief").Health != runstatus.HealthError {
		t.Fatalf("the app and the hook's row: %s, %+v", s.Head().Status.Health, s.Row("brief"))
	}
	if ok(a.graph.automationNamed("brief"))(t).assess().runs() {
		t.Fatal("a hook on a paused stream can run")
	}
	if v := ok(asked(a).StreamView("cal"))(t); v.Node.Status.Health != runstatus.HealthError {
		t.Fatalf("the paused stream's row: %+v", v)
	}

	s = pause(false)
	if s.Head().Status.Health != runstatus.HealthOK || node(s, "stream:cal").Status.Health != runstatus.HealthOK || node(s, "automation:brief").Status.Health != runstatus.HealthOK {
		t.Fatalf("resumed: %+v", s.Nodes)
	}
	if want := []string{"the stream cal is paused", "cal recovered"}; !slices.Equal(told, want) {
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
	x, err := a.find(Streams, "cal")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := asked(a).SetEnabled(x.Store(), x.Name(), false); err != nil {
		t.Fatal(err)
	}
	s := a.graph.shownAt(t, time.Now())
	if why := problemSaying(s.Reaching(), "the stream cal isn't trusted"); why == nil || !why.Setup {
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
		s := a.graph.shownAt(t, time.Now())
		for _, n := range reporters.Told(s, remembering(told...)) {
			told = append(told, n.About)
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
	e := s.Row("notes")
	if e.Health != runstatus.HealthError || problemSaying(e.Problems, "notes isn't trusted") == nil {
		t.Fatalf("its row: %s, %+v", e.Health, e.Problems)
	}
	review := runstatus.Target{Action: "show-run", Hook: "notes", Section: e.Section, Review: true}
	trusting := func(rs []runstatus.Reason) bool {
		return slices.ContainsFunc(rs, func(r runstatus.Reason) bool { return r.Setup && r.Target == review })
	}
	setup := ok(setupOf(a.graph))(t)
	if !trusting(s.Reaching()) || !trusting(e.Problems) || !slices.ContainsFunc(setup, func(p SetupProblem) bool { return p.Target == review }) {
		t.Fatalf("its trust doesn't open its review: %+v, %+v, %+v", s.Reaching(), e.Problems, setup)
	}
}

func gather[T thing](g *graph) {
	for n := range all[T](g) {
		for _, h := range n.tendedBy().sensors {
			_ = g.run(context.Background(), h)
		}
	}
}

func watchedAs(t *testing.T, a *App) (shows func(v StatusQuery) *runstatus.Status) {
	t.Helper()
	if err := a.graph.begins(t.Context())(t.Context()); err != nil {
		t.Fatal(err)
	}
	return func(v StatusQuery) *runstatus.Status {
		t.Helper()
		a.graph.disp.Wait()
		is, _ := a.graph.watching.shown()
		part := ok(is.partFor(v))(t)
		return decoded(t, part)
	}
}

func decoded(t *testing.T, is *encodedStatus) *runstatus.Status {
	t.Helper()
	var s runstatus.Status
	if err := json.Unmarshal(ok(json.Marshal(is))(t), &s); err != nil {
		t.Fatal(err)
	}
	return &s
}

func TestOnlyATickMovesValidUntil(t *testing.T) {
	a := testApp(t)
	shows := watchedAs(t, a)
	first := shows(StatusQuery{Detail: runstatus.DetailAll})
	tick := first.ValidUntil.Add(occurrence.TickEvery)
	if err := a.graph.writer.apply(&changeOf[*clockStream]{a.graph.clock(), func(n *clockStream) error { return n.ticked.holds(tick) }}); err != nil {
		t.Fatal(err)
	}
	if s := shows(StatusQuery{Detail: runstatus.DetailAll}); !s.ValidUntil.Equal(tick.Add(HeartbeatTTL)) || !reflect.DeepEqual(s.Nodes, first.Nodes) {
		t.Fatalf("after a tick: %+v", s)
	}
}

func TestARoutineWhoseTimePassedWithoutTheClockIsRed(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 * * * *\"\n", "true\n")
	setEnabled(t, a, "backup", true)
	now := time.Now()
	didnt := func() bool {
		return slices.ContainsFunc(judgedStatus(t, a, now).Reaching(), func(r runstatus.Reason) bool { return strings.Contains(r.Text, "backup didn't start at") })
	}
	ticked(t, a, "backup", now.Add(-3*time.Hour))
	if !didnt() {
		t.Fatal("not red though the clock stopped past its time")
	}
	ticked(t, a, "backup", now.Add(-time.Minute))
	if didnt() {
		t.Fatal("red while the clock keeps ticking")
	}
}

func TestWhatsShownAndWhatsAskedForAreTheSameInEveryDetail(t *testing.T) {
	a := testApp(t)
	writePrompt(t, a, "brief", "schedule: \"0 9 * * *\"\n")
	shows := watchedAs(t, a)
	a.graph.hasHeardAll()
	all := shows(StatusQuery{Detail: runstatus.DetailAll})
	if len(all.Nodes) == 0 || all.ValidUntil == nil {
		t.Fatalf("the status in all detail: %+v", all)
	}
	for _, v := range []StatusQuery{{Detail: runstatus.DetailAll}, {}, {Detail: runstatus.DetailMinimum}, {Own: true}} {
		if shown, asked := shows(v), decoded(t, ok(a.graph.watching.partNow(v))(t)); !evaluating.Same(shown, asked) {
			t.Errorf("%+v: shown %+v, asked for %+v", v, shown, asked)
		}
	}
	if tree := shows(StatusQuery{}); len(tree.Nodes) != len(all.Nodes) {
		t.Fatalf("the tree, the default: %+v", tree)
	}
	if minimum := shows(StatusQuery{Detail: runstatus.DetailMinimum}); len(minimum.Nodes) != 1 || minimum.Nodes[0].Status != all.Nodes[0].Status {
		t.Fatalf("the head alone: %+v", minimum)
	}
}

func TestEachSettingTheUsageIsMeasuredByHasItMeasuredAgain(t *testing.T) {
	was, measured := measureUsage, 0
	measureUsage = func(context.Context, *App, usageAsked) (usage.Report, error) { measured++; return usage.Report{}, nil }
	t.Cleanup(func() { measureUsage = was })
	a := testApp(t)
	read := func() int {
		t.Helper()
		before := measured
		told(t, a)
		change, err := readUsage(t.Context(), a, dispatch.Job{})
		if err != nil {
			t.Fatal(err)
		}
		if change != nil {
			if err := change(a.graph.backend()); err != nil {
				t.Fatal(err)
			}
		}
		return measured - before
	}
	if first, again := read(), read(); first != 1 || again != 0 {
		t.Fatalf("measured %d times, then %d with nothing changed", first, again)
	}
	for key, value := range map[string]string{"llm.backend": "claude-code", "llm.usage-limit": "50", "llm.budget.window": "2h", "llm.budget.window-usd": "1", "llm.budget.weekly-usd": "3"} {
		if err := (settings.Store{Path: a.Layout.Config()}).Set(key, value); err != nil {
			t.Fatal(err)
		}
		if n := read(); n != 1 {
			t.Errorf("%s changed, and it's measured %d times", key, n)
		}
	}
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1"})
	set := func(key, value string) error { _, err := asked(a).SetSetting(key, value); return err }
	turned := func(on bool) error { _, err := asked(a).SetEnabled(Providers, "mine", on); return err }
	worked(t, set("llm.backend", "mine"))
	for _, c := range []struct {
		what   string
		change func() error
	}{
		{"it moved to Anthropic's API", func() error { return set("providers.mine.url", "https://api.anthropic.com") }},
		{"it was disabled", func() error { return turned(false) }},
		{"it was enabled", func() error { return turned(true) }},
	} {
		before := measured
		if worked(t, c.change()); measured == before {
			t.Errorf("%s, and a scheduled run could start by what was measured before", c.what)
		}
	}
}
