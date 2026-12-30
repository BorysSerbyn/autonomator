//go:build unix

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestWhatTurnsRedAndRecoversAtOnceIsToldBoth(t *testing.T) {
	a := testApp(t)
	for _, name := range []string{"one", "two"} {
		trustedProgram(t, a, name, "", "true\n")
	}
	p := pipelineOf(t, a)
	ended := func(name string, outcome runstatus.Outcome) {
		now := time.Now()
		recordRun(a, occurrence.At(name, occurrence.Manual, now), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: outcome})
		p.disp.Wait()
	}
	ended("one", runstatus.OutcomeSuccess)
	ended("one", runstatus.OutcomeFailed)
	ended("two", runstatus.OutcomeFailed)
	ended("one", runstatus.OutcomeSuccess)
	p.disp.Wait()
	var told []string
	for _, n := range notificationsOf(t, a) {
		told = append(told, n.Title)
	}
	if want := []string{"one failed", "two failed", "one recovered"}; !slices.Equal(told, want) {
		t.Fatalf("told %q, want %q", told, want)
	}
}

func TestARunChangesTheVerdictOnlyOnceItEnds(t *testing.T) {
	for eachRun, onceItWorksAgain := range map[string]runstatus.Health{"supersedes-previous": runstatus.HealthOK, "stands-alone": runstatus.HealthAttention} {
		a := testApp(t)
		gate := filepath.Join(t.TempDir(), "ends-")
		addStream(t, a, "cal", "executable: ./watch\nmode: live\n", "true\n")
		addOnEvents(t, a, "notes", "program.yaml", recordingHook+"each-run: "+eachRun+"\n",
			"read ev; id=${ev#*'\"id\":\"'}; id=${id%%'\"'*}\nwhile [ ! -e '"+gate+"'$id ]; do sleep 0.01; done\nexit $(cat '"+gate+"'$id)\n")
		p := listen(t, a)
		p.disp.Wait()
		verdict, told, runs := runstatus.HealthOK, []string(nil), 0
		shows := func(when string, running bool) {
			t.Helper()
			is := judgedStatus(t, a, time.Now()).Row("notes")
			var titles []string
			for _, n := range notificationsOf(t, a) {
				titles = append(titles, n.Title)
			}
			if is.Health != verdict || is.Running != running || !slices.Equal(titles, told) {
				t.Errorf("%s, %s: %s, running %v, told %q; want %s, %v, %q", eachRun, when, is.Health, is.Running, titles, verdict, running, told)
			}
		}
		run := func(exits string, becomes runstatus.Health, tells ...string) {
			t.Helper()
			now, id := time.Now(), fmt.Sprint("m", runs)
			runs++
			recordRan(t, a, "notes", runstatus.Run{ID: "notes/waits", StartedAt: now, QueuedAt: &now, Outcome: runstatus.OutcomeQueued})
			p.disp.Wait()
			shows("while a run waits", false)
			x := a.graph.automation("notes")
			if err := a.change(&changeOf[*automation]{x, func(n *automation) error {
				n.forgetsRuns(func(r *unwrittenRun) bool { return r.ID == "notes/waits" })
				return nil
			}}); err != nil {
				t.Fatal(err)
			}
			p.prints("cal", []occurrence.Observed{event(id, "meeting.started", now)})
			until(t, "ran", func() bool {
				last := x.lastRun()
				return last != nil && last.Outcome == runstatus.OutcomeRunning && last.Deadline != nil
			})
			shows("while a run goes", true)
			if err := os.WriteFile(gate+id, []byte(exits), 0o600); err != nil {
				t.Fatal(err)
			}
			p.disp.Wait()
			verdict, told = becomes, append(told, tells...)
			shows("once a run exited with "+exits, false)
		}
		run("0", runstatus.HealthOK)
		run("1", runstatus.HealthError, "notes failed")
		run("1", runstatus.HealthError)
		run("0", onceItWorksAgain, "notes recovered")
		run("0", onceItWorksAgain)
		run("1", runstatus.HealthError, "notes failed")
	}
}

func TestANotificationKnowsWhichChangeItTellsOf(t *testing.T) {
	a := testApp(t)
	trustedProgram(t, a, "one", "", "true\n")
	p := pipelineOf(t, a)
	p.disp.Wait()
	now := time.Now()
	recordRun(a, occurrence.At("one", occurrence.Manual, now), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeFailed})
	p.disp.Wait()
	changes := a.graph.evaluatorsFacts().Changes
	notified := slices.IndexFunc(changes, func(c ChangeFacts) bool { return slices.Contains(c.State, partOf(notifyToolKey, theNotices)) })
	if notified < 0 || changes[notified].Because == nil {
		t.Fatalf("one failed, and the changes are %+v", changes)
	}
	red := slices.IndexFunc(changes, func(c ChangeFacts) bool { return c.Began.Equal(*changes[notified].Because) })
	turnedRed := func(r RanFacts) bool {
		return r.Evaluator == partOf(automationKey+"one", TheStatus) && r.New && r.Health == runstatus.HealthError
	}
	if red < 0 || !slices.ContainsFunc(changes[red].Ran, turnedRed) {
		t.Errorf("the notification is put down to %s, and the changes are %+v", changes[notified].Because, changes)
	}
}

func TestTheLogSaysWhatTurnedEachOneRed(t *testing.T) {
	logged := theLog(t)
	a := testApp(t)
	for _, name := range []string{"one", "two"} {
		trustedProgram(t, a, name, "", "true\n")
	}
	p := pipelineOf(t, a)
	ended := func(name string, outcome runstatus.Outcome) string {
		p.disp.Wait()
		before, now := len(logged()), time.Now()
		recordRun(a, occurrence.At(name, occurrence.Manual, now), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: outcome})
		p.disp.Wait()
		return logged()[before:]
	}
	whatsAbove := map[string][]string{"one": {", core: status → red\n", "core: status with the remotes → red\n"}, "two": {": status → red\n", " more ran\n"}}
	for _, name := range []string{"one", "two"} {
		said, at := ended(name, runstatus.OutcomeFailed), 0
		for _, next := range append([]string{"status: automation:" + name, "turned red: automation:" + name + ", once automation:" + name + ": unwritten changed at ",
			"\n    +", ": how its runs go → something new\n", ": verdict → something new\n", "automation:" + name}, whatsAbove[name]...) {
			found := strings.Index(said[at:], next)
			if found < 0 {
				t.Fatalf("%s failed, and %q isn't there, or not in its place:\n%s", name, next, said)
			}
			at += found
		}
		told, filed := strings.Index(said, "notifying: automation:"+name+" is red\n"), strings.Index(said, "notified: automation:"+name+" is red\n")
		if told < 0 || filed < told {
			t.Errorf("which notifications it reached isn't there:\n%s", said)
		}
	}
	if said := ended("one", runstatus.OutcomeSuccess); strings.Contains(said, "turned red") || !strings.Contains(said, "notified: automation:one recovered\n") {
		t.Errorf("one recovered:\n%s", said)
	}
}

func TestNothingIsLoggedRedBeforeTheAppShowsIt(t *testing.T) {
	logged := theLog(t)
	a := testApp(t)
	for _, name := range []string{"one", "two"} {
		trustedProgram(t, a, name, "", "true\n")
	}
	g := a.graph
	ended := func(name string, outcome runstatus.Outcome) {
		now := time.Now()
		recordRun(a, occurrence.At(name, occurrence.Manual, now), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: outcome})
		g.disp.Wait()
	}
	p := newPipeline(t.Context(), a)
	t.Cleanup(p.stop)
	_ = g.writer.applyAndAwait(t.Context(), &everythingChanged{})
	worked(t, g.begins(t.Context())(t.Context()))
	ended("one", runstatus.OutcomeFailed)
	ended("two", runstatus.OutcomeFailed)
	ended("two", runstatus.OutcomeSuccess)
	if said := logged(); strings.Contains(said, "red") {
		t.Errorf("while the app is grey, it's logged that something is red:\n%s", said)
	}
	g.hasHeardAll()
	g.disp.Wait()
	if said := logged(); !strings.Contains(said, "turned red: automation:one, once automation:one: unwritten") || strings.Contains(said, "automation:two") {
		t.Errorf("once it isn't grey, one is red and two isn't:\n%s", said)
	}
}

func TestARemotesRedIsPutDownToWhatTheRemoteSaid(t *testing.T) {
	logged := theLog(t)
	a := testApp(t)
	trustedProgram(t, a, "one", "", "true\n")
	if err := remote.Write(a.Layout.Remotes(), "homelab", remote.Address{Destination: "me@homelab", Command: "autono"}); err != nil {
		t.Fatal(err)
	}
	a = reloaded(t, a)
	g := a.graph
	pipelineOf(t, a)
	hears := func(said remote.Heard) {
		var data map[string]any
		worked(t, json.Unmarshal(ok(json.Marshal(said))(t), &data))
		hearOn(g, g.remoteNode("homelab"), occurrence.Observed{ID: "1", Type: said.Type, Data: data, At: time.Now()})
	}
	broke := runstatus.Reason{Text: "gmail can't be reached", Health: runstatus.HealthError, Node: "plugin:gmail"}
	hears(remote.Heard{Message: remote.Message{Type: "connected"}})
	g.disp.Wait()
	now := time.Now()
	recordRun(a, occurrence.At("one", occurrence.OnEvent, now), runstatus.Run{StartedAt: now, FinishedAt: &now, Outcome: runstatus.OutcomeSuccess})
	hears(remote.Heard{Message: remote.Message{Type: "status", Status: &runstatus.Status{Nodes: []runstatus.Node{
		{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthError}, ProblemsBelow: []runstatus.Reason{broke}, Below: []string{"plugin:gmail"}},
		{Key: "plugin:gmail", Name: "gmail", Status: runstatus.NodeStatus{Health: runstatus.HealthError}, Problems: []runstatus.Reason{broke}},
	}}}})
	g.disp.Wait()
	_, said, _ := strings.Cut(logged(), "turned red: ")
	if !strings.HasPrefix(said, "plugin:homelab:gmail, once remote:homelab: ") || strings.Contains(said, "automation:one") {
		t.Errorf("what turned a remote's plugin red:\n%s", said)
	}
}

func TestAReporterThatFailsShowsOnTheAppAlone(t *testing.T) {
	for _, telling := range []string{"true", "false"} {
		a := testApp(t)
		writeFile(t, a.Layout.Config(), "settings:\n  "+failureNotificationsSetting+": "+telling+"\n")
		a.LoadInstallations()
		worked(t, a.graph.begins(t.Context())(t.Context()))
		a.graph.disp.Close()
		for _, name := range []string{"log status changes", "notify of status changes"} {
			h, _ := hookNamed(a.graph, name).(*Reporter)
			h.record("", errors.New("no"))
		}
		var shown []string
		for _, r := range judgedStatus(t, a, time.Now()).Reaching() {
			shown = append(shown, r.Node+": "+r.Text)
		}
		if want := []string{"core: can't log status changes: no", "core: can't notify of status changes: no"}; !slices.Equal(shown, want) {
			t.Errorf("failure notifications %s: shown %q, want %q", telling, shown, want)
		}
	}
}

type listening struct {
	t *testing.T
	a *App
}

func (w listening) says(health map[string]runstatus.Health, want ...string) {
	w.t.Helper()
	s := w.a.graph.shownAt(w.t, time.Now())
	for name, want := range health {
		if got := s.Row(name).Health; got != want {
			w.t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	var titles []string
	for _, n := range reporters.Told(s, w.a.graph.notifyTool().told()) {
		titles = append(titles, n.Title)
		if err := w.a.graph.writer.apply(Notification{Notice: n}); err != nil {
			w.t.Fatal(err)
		}
	}
	if !slices.Equal(titles, want) {
		w.t.Errorf("told: %q, want %q", titles, want)
	}
}

func (w listening) runs(name string) error {
	n := w.a.graph.automation(name)
	return (&automationRun{g: w.a.graph, n: n, def: n.runnable(), occ: occurrence.At(name, occurrence.Manual, time.Now()), log: io.Discard}).run(w.t.Context())
}

func (w listening) checks(things ...statustree.Node) {
	w.t.Helper()
	for _, n := range things {
		if err := w.a.graph.run(w.t.Context(), n.(thing).check()); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w listening) stopped(name, by string, outcome runstatus.Outcome) {
	w.t.Helper()
	err := w.runs(name)
	if run := w.a.graph.automation(name).lastRun(); err == nil || run.StoppedBy != by || run.Outcome != outcome {
		w.t.Fatalf("%s: %v, recorded as %+v", name, err, run)
	}
}

func (w listening) ran(name string) {
	w.t.Helper()
	if err := w.runs(name); err != nil {
		w.t.Fatalf("%s: %v", name, err)
	}
}

const red, green = runstatus.HealthError, runstatus.HealthOK

const notInstalled = "it isn't installed"

func promptsOnABackend(t *testing.T, names ...string) (listening, *fakeModel) {
	t.Helper()
	a, answers := testApp(t), make(chan struct{})
	close(answers)
	m := &fakeModel{gate: answers}
	useModel(t, a, m)
	for _, name := range names {
		addOnEvents(t, a, name, name+".prompt", "---\nautonomator.schedule: \"0 0 1 1 *\"\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo.\n", "")
		setEnabled(t, a, name, true)
	}
	return listening{t, a}, m
}

func TestABrokenBackendIsToldOnceHoweverManyPromptsItStops(t *testing.T) {
	w, m := promptsOnABackend(t, "brief", "sorter")
	addOnEvents(t, w.a, "backup", "routine.yaml", "executable: ./act\nwrites: false\nschedule: \"0 0 1 1 *\"\n", "exit 1\n")
	setEnabled(t, w.a, "backup", true)
	m.wrong = "it isn't installed"
	w.checks(usedProvider(w.a.graph))
	w.says(map[string]runstatus.Health{"brief": red, "sorter": red, "backup": green})
	w.stopped("brief", "provider:claude-code", runstatus.OutcomeFailed)
	w.says(nil, notInstalled)
	if n := notificationsOf(t, w.a)[0]; n.Action != "show-setup" {
		t.Fatalf("it opens %+v", n.Target)
	}
	w.stopped("sorter", "provider:claude-code", runstatus.OutcomeFailed)
	w.says(nil)

	m.wrong = ""
	w.checks(usedProvider(w.a.graph))
	w.says(map[string]runstatus.Health{"brief": red, "sorter": red}, "claude-code recovered")
	w.says(nil)
	m.wrong = "it isn't installed"
	w.checks(usedProvider(w.a.graph))
	w.says(nil)
	w.stopped("brief", "provider:claude-code", runstatus.OutcomeFailed)
	w.says(nil, notInstalled)

	m.wrong = ""
	w.ran("brief")
	w.ran("sorter")
	w.says(map[string]runstatus.Health{"brief": green, "sorter": green}, "claude-code recovered")
	if err := w.runs("backup"); err == nil {
		t.Fatal("a program that fails didn't")
	}
	w.says(map[string]runstatus.Health{"backup": red, "brief": green}, "backup failed")
}

func TestABrokenProviderIsRedAndToldOnceWhateverUsesItUntilItsDisabled(t *testing.T) {
	a, was := testApp(t), whatItServes
	const down = "nothing answers at it"
	whatItServes = func(context.Context, llm.ServesModels, ...string) llm.Served {
		return llm.Served{Problem: down, Unreachable: true}
	}
	t.Cleanup(func() { whatItServes = was })
	addProvider(t, a, "mine", map[string]string{"url": "http://localhost:1/v1", "model": "small"})
	for _, name := range []string{"brief", "sorter"} {
		writePrompt(t, a, name, "autonomator.outcome: {done: Done, nothingToDo: []}\n")
		setEnabled(t, a, name, true)
	}
	providers := func(names ...string) {
		t.Helper()
		for _, name := range names {
			worked(t, a.graph.run(t.Context(), a.graph.provider(name).checker))
			worked(t, a.graph.run(t.Context(), a.graph.provider(name).asker))
		}
	}
	providers("mine", testProvider)
	w := listening{t, a}
	health := func(want runstatus.Health) {
		t.Helper()
		if got := a.graph.shownAt(t, time.Now()).Nodes[0].Status.Health; got != want {
			t.Errorf("the app is %s, want %s", got, want)
		}
	}
	w.says(map[string]runstatus.Health{"brief": red, "sorter": red}, down, down)
	w.says(nil)
	worked(t, asked(a).EnableProvider(testProvider, false))
	for _, name := range []string{"brief", "sorter"} {
		setEnabled(t, a, name, false)
	}
	health(red)
	worked(t, asked(a).EnableProvider("mine", false))
	health(runstatus.HealthAttention)
}

func TestARunStoppedByWhatIsWellAgainBeforeItsHeardIsToldItself(t *testing.T) {
	w, m := promptsOnABackend(t, "brief")
	m.wrong = "it isn't installed"
	w.checks(usedProvider(w.a.graph))
	w.stopped("brief", "provider:claude-code", runstatus.OutcomeFailed)
	m.wrong = ""
	w.checks(usedProvider(w.a.graph))
	w.says(map[string]runstatus.Health{"brief": red}, "brief failed")
	w.ran("brief")
	w.says(map[string]runstatus.Health{"brief": green}, "brief recovered")
}

func TestARunIsNeverRefusedOnAnOldReading(t *testing.T) {
	w, m := promptsOnABackend(t, "brief")
	m.wrong = "it isn't installed"
	w.checks(usedProvider(w.a.graph))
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
	w := listening{t, a}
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

func calServer(t *testing.T) (url string, refuses *atomic.Pointer[string]) {
	t.Helper()
	srv, refuses := sdk.NewServer(&sdk.Implementation{Name: "cal"}, nil), &atomic.Pointer[string]{}
	sdk.AddTool(srv, &sdk.Tool{Name: "ping", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{}, nil, nil
	})
	answers := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if what := refuses.Load(); what != nil && strings.Contains(string(body), *what) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		answers.ServeHTTP(w, r)
	}))
	t.Cleanup(h.Close)
	return h.URL, refuses
}

func promptsOnCal(t *testing.T, config string, names ...string) (listening, *Plugin) {
	t.Helper()
	a := testApp(t)
	addPlugin(t, a, "cal", config)
	for _, name := range names {
		writePrompt(t, a, name, "autonomator.servers: [cal]\ntools: [ping]\nautonomator.schedule: \"0 0 1 1 *\"\n")
	}
	answers := make(chan struct{})
	close(answers)
	useModel(t, a, &fakeModel{gate: answers})
	for _, name := range names {
		setEnabled(t, a, name, true)
	}
	return listening{t, a}, slices.Collect(all[*Plugin](loaded(a)))[0]
}

func TestASignInSeveralShareIsToldOnce(t *testing.T) {
	url, _ := calServer(t)
	w, cal := promptsOnCal(t, "url: "+url+"\nauth: headers\nheaders: {Key: \"{cal-key}\"}\n", "agenda", "digest")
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

func TestASignInRefusedInTheMiddleOfARunIsToldAsItsOwn(t *testing.T) {
	for _, what := range []string{"", "tools/call"} {
		t.Run("refused "+what, func(t *testing.T) {
			url, refuses := calServer(t)
			w, cal := promptsOnCal(t, "url: "+url+"\nauth: oauth\n", "agenda", "digest")
			answers := make(chan struct{})
			close(answers)
			useModel(t, w.a, &fakeModel{gate: answers, calls: "ping"})
			if err := w.a.Plugins.Client.Tokens.Save("cal", `{"clientId":"x","tokenUrl":"`+url+`","token":{"access_token":"old","expiry":"2099-01-01T00:00:00Z"}}`); err != nil {
				t.Fatal(err)
			}
			w.checks(w.a.graph.signIn("cal"), cal)
			w.says(nil)
			refuses.Store(&what)
			w.stopped("agenda", "sign-in:cal", runstatus.OutcomeNeedsReauth)
			w.says(map[string]runstatus.Health{"digest": red}, "cal isn't signed in")
			w.stopped("digest", "sign-in:cal", runstatus.OutcomeNeedsReauth)
			w.says(nil)
		})
	}
}
