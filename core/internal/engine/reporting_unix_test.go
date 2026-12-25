//go:build unix

package engine

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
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
	for _, n := range reporters.Told(s, w.a.graph.notifyTool().toldRed()) {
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

func TestABrokenBackendIsToldOnceHoweverManyPromptsItStops(t *testing.T) {
	a := testApp(t)
	answers := make(chan struct{})
	close(answers)
	useModel(t, a, &fakeModel{gate: answers})
	prompts := []string{"brief", "sorter"}
	for _, name := range prompts {
		addOnEvents(t, a, name, name+".prompt", "---\nautonomator.schedule: \"0 0 1 1 *\"\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
		setEnabled(t, a, name, true)
	}
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\n", "exit 1\n")
	setEnabled(t, a, "backup", true)
	backend := func(broken string) {
		t.Helper()
		is := backendReading{chosen: true, able: llm.AbleToRunAll{}, readFor: chosenIn(a.Settings(), nil)}
		if broken != "" {
			is.state = llm.State{Name: "claude-code", Problem: said.T(broken)}
		}
		if err := a.graph.loop.apply(&owned[*backendNode]{a.graph.backend(), func(n *backendNode) (bool, error) { return holds(&n.reading, is), nil }}); err != nil {
			t.Fatal(err)
		}
	}
	const red, green = runstatus.HealthError, runstatus.HealthOK
	w := hearing{t, a}
	backend("Claude Code isn't installed")
	w.says(map[string]runstatus.Health{"brief": red, "sorter": red, "backup": green})
	for i, name := range prompts {
		if err := w.runs(name); err == nil || !strings.HasPrefix(err.Error(), "Runs with claude-code, but Claude Code isn't installed: choose the backend: `autono settings") {
			t.Fatalf("%s: %v", name, err)
		}
		if run := a.graph.automation(name).hook.LastRun(); run.StoppedBy != "backend" || run.Outcome != runstatus.OutcomeFailed {
			t.Fatalf("%s is recorded as %+v", name, run)
		}
		w.says(map[string]runstatus.Health{name: red}, []string{"Runs with claude-code, but Claude Code isn't installed"}[min(i, 1):]...)
	}
	backend("")
	w.says(map[string]runstatus.Health{"brief": red, "sorter": red}, "backend recovered")
	for _, name := range prompts {
		if err := w.runs(name); err != nil {
			t.Fatal(err)
		}
		w.says(map[string]runstatus.Health{name: green})
	}

	if err := w.runs("backup"); err == nil {
		t.Fatal("a program that fails didn't")
	}
	w.says(map[string]runstatus.Health{"backup": red, "brief": green}, "backup failed")
}

func TestWhatFailedByItselfHasntRecoveredWhenItsNextRunIsStopped(t *testing.T) {
	a := testApp(t)
	addOnEvents(t, a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\nsecrets:\n  - name: token\n", "exit 1\n")
	setEnabled(t, a, "backup", true)
	stored := func(v string) {
		t.Helper()
		key := secretOf(Hooks, "backup", a.graph.automation("backup").definition.Load().Program.Secrets[0]).Key
		if err := errors.Join(a.Plugins.Secrets.Set(key, v), a.graph.run(t.Context(), a.graph.signIn("backup").checker)); err != nil {
			t.Fatal(err)
		}
	}
	w := hearing{t, a}
	stored("s3cret")
	_ = w.runs("backup")
	w.says(nil, "backup failed")
	if err := errors.Join(a.Plugins.Secrets.Delete(secretOf(Hooks, "backup", a.graph.automation("backup").definition.Load().Program.Secrets[0]).Key),
		a.graph.run(t.Context(), a.graph.signIn("backup").checker)); err != nil {
		t.Fatal(err)
	}
	_ = w.runs("backup")
	w.says(nil, "backup isn't signed in")
	stored("s3cret")
	w.says(nil, "backup recovered")
}

func TestASignInSeveralShareIsToldOnce(t *testing.T) {
	a := permApp(t, "mcpServers:\n  cal:\n    command: /bin/false\n    env: {KEY: \"{cal-key}\"}\n")
	for _, name := range []string{"agenda", "digest"} {
		writePrompt(t, a, name, "autonomator.servers: [cal]\nautonomator.schedule: \"0 0 1 1 *\"\n")
	}
	useModel(t, a, &fakeModel{})
	setEnabled(t, a, "agenda", true)
	setEnabled(t, a, "digest", true)
	cal := all[*Plugin](loaded(a))[0]
	pluginSees := func(signedOut bool) {
		t.Helper()
		reach := pluginReach{of: cal.definition.Load(), signIn: signedOut, listed: !signedOut, at: time.Now()}
		if err := a.graph.loop.apply(&owned[*Plugin]{cal, func(p *Plugin) (bool, error) { return holds(&p.reach, reach), nil }}); err != nil {
			t.Fatal(err)
		}
	}
	stopped := func(name string) {
		t.Helper()
		if err := (hearing{t, a}).runs(name); err == nil {
			t.Fatalf("%s ran", name)
		}
		if run := a.graph.automation(name).hook.LastRun(); run.StoppedBy != "sign-in:cal" || run.Outcome != runstatus.OutcomeNeedsReauth {
			t.Fatalf("%s is recorded as %+v", name, run)
		}
	}
	h := hearing{t, a}
	gather[*SignIn](a.graph)
	pluginSees(false)
	h.says(nil)
	stopped("agenda")
	h.says(nil, "cal isn't signed in")
	pluginSees(true)
	h.says(nil)
	stopped("digest")
	h.says(nil)
	if err := a.Plugins.Secrets.Set("cal-key", "s3cret"); err != nil {
		t.Fatal(err)
	}
	gather[*SignIn](a.graph)
	pluginSees(false)
	h.says(map[string]runstatus.Health{"agenda": runstatus.HealthError, "digest": runstatus.HealthError}, "cal recovered")
}

func TestASignInRefusedInTheMiddleOfARunIsItsPlugins(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	a := permApp(t, "mcpServers:\n  cal:\n    url: "+srv.URL+"\n    auth: oauth\n")
	if err := a.Plugins.Client.Tokens.Save("cal", `{"clientId":"x","tokenUrl":"`+srv.URL+`","token":{"access_token":"old","expiry":"2099-01-01T00:00:00Z"}}`); err != nil {
		t.Fatal(err)
	}
	writePrompt(t, a, "agenda", "autonomator.servers: [cal]\nautonomator.schedule: \"0 0 1 1 *\"\n")
	useModel(t, a, &fakeModel{})
	setEnabled(t, a, "agenda", true)
	cal := all[*Plugin](loaded(a))[0]
	gather[*SignIn](a.graph)
	reach := pluginReach{of: cal.definition.Load(), listed: true, at: time.Now()}
	if err := a.graph.loop.apply(&owned[*Plugin]{cal, func(p *Plugin) (bool, error) { return holds(&p.reach, reach), nil }}); err != nil {
		t.Fatal(err)
	}
	h := hearing{t, a}
	h.says(nil)
	if err := h.runs("agenda"); !errors.Is(err, mcp.ErrNeedsReauth) {
		t.Fatalf("run: %v", err)
	}
	if run := a.graph.automation("agenda").hook.LastRun(); run.StoppedBy != "plugin:cal" {
		t.Fatalf("recorded as %+v", run)
	}
	h.says(nil, "the plugin cal isn't signed in")
}
