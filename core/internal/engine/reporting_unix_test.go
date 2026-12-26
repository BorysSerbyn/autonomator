//go:build unix

package engine

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestChangesThatCameBeforeAReporterReadAreAllTold(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"one", "two"} {
		trustedProgram(t, a, name, "", "true\n")
	}
	g, judged := a.graph, newJudging(a.graph, nil)
	g.judged = judged
	tell := func() {
		for _, h := range g.ownHooks() {
			if h.Name == notifyingOfStatusChanges {
				if err := g.runOwn(context.Background(), h, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.OnEvent, time.Now())}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	ended := func(name string, outcome runstatus.Outcome) {
		now := time.Now()
		recordRun(a, occurrence.At(name, occurrence.OnEvent, now), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: outcome})
		if err := judged.judge(); err != nil {
			t.Fatal(err)
		}
	}
	ended("one", runstatus.OutcomeSuccess)
	tell()
	ended("one", runstatus.OutcomeFailed)
	ended("two", runstatus.OutcomeFailed)
	ended("one", runstatus.OutcomeSuccess)
	tell()
	tell()
	var told []string
	for _, n := range notificationsOf(t, a) {
		told = append(told, n.Title)
	}
	if want := []string{"one failed", "two failed", "one recovered"}; !slices.Equal(told, want) {
		t.Fatalf("told %q, want %q", told, want)
	}
}

type hearing struct {
	t *testing.T
	a *App
}

func (w hearing) says(health map[string]runstatus.Health, want ...string) {
	w.t.Helper()
	s := ok(w.a.graph.snapshot(time.Now(), StatusQuery{}))(w.t)
	for name, want := range health {
		if got := s.Row(name).Health; got != want {
			w.t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	var titles []string
	for _, n := range reporters.Told(s, w.a.graph.notifyTool().told()) {
		titles = append(titles, n.Title)
		if err := w.a.graph.loop.submit(&reporting, Changes{Notifications: []Notification{{Notice: n}}}); err != nil {
			w.t.Fatal(err)
		}
	}
	if !slices.Equal(titles, want) {
		w.t.Errorf("told: %q, want %q", titles, want)
	}
}

func (w hearing) runs(name string) error {
	n := w.a.graph.automation(name)
	due := dispatch.Due{Occurrence: occurrence.At(name, occurrence.Manual, time.Now()), Staleness: dispatch.NeverStale}
	return (&automationRun{g: w.a.graph, n: n, def: n.runnable(), d: due, log: io.Discard}).run(w.t.Context())
}

func (w hearing) checks(things ...statustree.Node) {
	w.t.Helper()
	for _, n := range things {
		if err := w.a.graph.run(w.t.Context(), n.(keepsElements).check()); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w hearing) stopped(name, by string, outcome runstatus.Outcome) {
	w.t.Helper()
	err := w.runs(name)
	if run := w.a.graph.automation(name).hook.LastRun(); err == nil || run.StoppedBy != by || run.Outcome != outcome {
		w.t.Fatalf("%s: %v, recorded as %+v", name, err, run)
	}
}

func (w hearing) ran(name string) {
	w.t.Helper()
	if err := w.runs(name); err != nil {
		w.t.Fatalf("%s: %v", name, err)
	}
}

const red, green = runstatus.HealthError, runstatus.HealthOK

const notInstalled = "Runs with claude-code, but it isn't installed"

func promptsOnABackend(t *testing.T, names ...string) (hearing, *fakeModel) {
	t.Helper()
	a, answers := testApp(t), make(chan struct{})
	close(answers)
	m := &fakeModel{gate: answers}
	useModel(t, a, m)
	for _, name := range names {
		addOnEvents(t, a, name, name+".prompt", "---\nautonomator.schedule: \"0 0 1 1 *\"\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
		setEnabled(t, a, name, true)
	}
	return hearing{t, a}, m
}

func TestABrokenBackendIsToldOnceHoweverManyPromptsItStops(t *testing.T) {
	w, m := promptsOnABackend(t, "brief", "sorter")
	addOnEvents(t, w.a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\n", "exit 1\n")
	setEnabled(t, w.a, "backup", true)
	m.wrong = "it isn't installed"
	w.checks(w.a.graph.backend())
	w.says(map[string]runstatus.Health{"brief": red, "sorter": red, "backup": green})
	w.stopped("brief", "backend", runstatus.OutcomeFailed)
	w.says(nil, notInstalled)
	if n := notificationsOf(t, w.a)[0]; n.Action != "show-setup" {
		t.Fatalf("it opens %+v", n.Target)
	}
	w.stopped("sorter", "backend", runstatus.OutcomeFailed)
	w.says(nil)

	m.wrong = ""
	w.checks(w.a.graph.backend())
	w.says(map[string]runstatus.Health{"brief": red, "sorter": red}, "backend recovered")
	w.says(nil)
	m.wrong = "it isn't installed"
	w.checks(w.a.graph.backend())
	w.says(nil)
	w.stopped("brief", "backend", runstatus.OutcomeFailed)
	w.says(nil, notInstalled)

	m.wrong = ""
	w.ran("brief")
	w.ran("sorter")
	w.says(map[string]runstatus.Health{"brief": green, "sorter": green}, "backend recovered")
	if err := w.runs("backup"); err == nil {
		t.Fatal("a program that fails didn't")
	}
	w.says(map[string]runstatus.Health{"backup": red, "brief": green}, "backup failed")
}

func TestARunStoppedByWhatIsWellAgainBeforeItsHeardIsToldItself(t *testing.T) {
	w, m := promptsOnABackend(t, "brief")
	m.wrong = "it isn't installed"
	w.checks(w.a.graph.backend())
	w.stopped("brief", "backend", runstatus.OutcomeFailed)
	m.wrong = ""
	w.checks(w.a.graph.backend())
	w.says(map[string]runstatus.Health{"brief": red}, "brief failed")
	w.ran("brief")
	w.says(map[string]runstatus.Health{"brief": green}, "brief recovered")
}

func TestARunIsNeverRefusedOnAnOldReading(t *testing.T) {
	w, m := promptsOnABackend(t, "brief")
	m.wrong = "it isn't installed"
	w.checks(w.a.graph.backend())
	m.wrong = ""
	w.ran("brief")

	addOnEvents(t, w.a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\nsecrets:\n  - name: token\n", "true\n")
	setEnabled(t, w.a, "backup", true)
	w.checks(w.a.graph.signIn("backup"))
	w.stopped("backup", "sign-in:backup", runstatus.OutcomeNeedsReauth)
	if err := w.a.Plugins.Secrets.Set(tokenOf(w.a, "backup"), "s3cret"); err != nil {
		t.Fatal(err)
	}
	w.ran("backup")
}

func tokenOf(a *App, name string) string {
	return secretOf(Hooks, name, a.graph.automation(name).definition.Load().Program.Secrets[0]).Key
}

func TestWhatFailedByItselfHasntRecoveredWhenItsNextRunIsStopped(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\nsecrets:\n  - name: token\n", "exit 1\n")
	setEnabled(t, a, "backup", true)
	w := hearing{t, a}
	if err := a.Plugins.Secrets.Set(tokenOf(a, "backup"), "s3cret"); err != nil {
		t.Fatal(err)
	}
	_ = w.runs("backup")
	w.says(nil, "backup failed")
	if err := a.Plugins.Secrets.Delete(tokenOf(a, "backup")); err != nil {
		t.Fatal(err)
	}
	w.checks(a.graph.signIn("backup"))
	w.stopped("backup", "sign-in:backup", runstatus.OutcomeNeedsReauth)
	w.says(map[string]runstatus.Health{"backup": red}, "backup isn't signed in")
}

func calServer(t *testing.T) (url string, refuses *atomic.Bool) {
	t.Helper()
	srv, refuses := sdk.NewServer(&sdk.Implementation{Name: "cal"}, nil), &atomic.Bool{}
	sdk.AddTool(srv, &sdk.Tool{Name: "ping"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{}, nil, nil
	})
	answers := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuses.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		answers.ServeHTTP(w, r)
	}))
	t.Cleanup(h.Close)
	return h.URL, refuses
}

func promptsOnCal(t *testing.T, config string, names ...string) (hearing, *Plugin) {
	t.Helper()
	a := permApp(t, "mcpServers:\n  cal:\n"+config)
	for _, name := range names {
		writePrompt(t, a, name, "autonomator.servers: [cal]\nautonomator.schedule: \"0 0 1 1 *\"\n")
	}
	answers := make(chan struct{})
	close(answers)
	useModel(t, a, &fakeModel{gate: answers})
	for _, name := range names {
		setEnabled(t, a, name, true)
	}
	return hearing{t, a}, all[*Plugin](loaded(a))[0]
}

func TestASignInSeveralShareIsToldOnce(t *testing.T) {
	url, _ := calServer(t)
	w, cal := promptsOnCal(t, "    url: "+url+"\n    auth: headers\n    headers: {Key: \"{cal-key}\"}\n", "agenda", "digest")
	signIn := w.a.graph.signIn("cal")
	w.checks(signIn, cal)
	w.says(map[string]runstatus.Health{"agenda": red, "digest": red})
	w.stopped("agenda", "sign-in:cal", runstatus.OutcomeNeedsReauth)
	w.says(nil, "cal isn't signed in")
	w.stopped("digest", "sign-in:cal", runstatus.OutcomeNeedsReauth)
	w.says(nil)
	if err := w.a.Plugins.Secrets.Set("cal-key", "s3cret"); err != nil {
		t.Fatal(err)
	}
	w.checks(signIn, cal)
	w.says(map[string]runstatus.Health{"agenda": red, "digest": red}, "cal recovered")
}

func TestASignInRefusedInTheMiddleOfARunIsItsPlugins(t *testing.T) {
	url, refuses := calServer(t)
	w, cal := promptsOnCal(t, "    url: "+url+"\n    auth: oauth\n", "agenda")
	if err := w.a.Plugins.Client.Tokens.Save("cal", `{"clientId":"x","tokenUrl":"`+url+`","token":{"access_token":"old","expiry":"2099-01-01T00:00:00Z"}}`); err != nil {
		t.Fatal(err)
	}
	w.checks(w.a.graph.signIn("cal"), cal)
	w.says(nil)
	refuses.Store(true)
	w.stopped("agenda", "plugin:cal", runstatus.OutcomeNeedsReauth)
	w.says(nil, "the plugin cal isn't signed in")
}
