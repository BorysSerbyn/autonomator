//go:build unix

package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func appFolder(t *testing.T, dir, running, start string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeExe(t, dir, "running", running)
	writeExe(t, dir, "start", start)
	writeExe(t, dir, "stop", "true\n")
	path := filepath.Join(dir, apps.File)
	if err := os.WriteFile(path, []byte("running: ./running\nstart: ./start\nstop: ./stop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func addApp(t *testing.T, a *App, name, running, start string, trusted bool) {
	t.Helper()
	if _, err := a.AddExternalApp(context.Background(), name, appFolder(t, t.TempDir(), running, start), false); err != nil {
		t.Fatal(err)
	}
	a.LoadInstallations()
	if trusted {
		x, err := a.Installation(Apps, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Trust(x); err != nil {
			t.Fatal(err)
		}
	}
}

func starts(log string) int {
	b, _ := os.ReadFile(log)
	return strings.Count(string(b), "\n")
}

func serving(name string) func(pluginapi.Host) (*sdk.Server, error) {
	return func(pluginapi.Host) (*sdk.Server, error) {
		return sdk.NewServer(&sdk.Implementation{Name: name}, nil), nil
	}
}

func setupAbout(t *testing.T, a *App, name string) *SetupProblem {
	t.Helper()
	ps, err := setupOf(a.graph)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if strings.Contains(p.Text, name) {
			return &p
		}
	}
	return nil
}

func TestTheDaemonKeepsAppsOpen(t *testing.T) {
	bridge := pluginapi.Plugin{Name: "bridge", Dependencies: []pluginapi.Dependency{pluginapi.App("bridge-app")}, InProcess: &pluginapi.InProcess{Serve: serving("bridge")}}
	calendar := pluginapi.Plugin{Name: "calendar", InProcess: &pluginapi.InProcess{Serve: serving("calendar"),
		Dependencies: func(pluginapi.Host) []pluginapi.Dependency { return []pluginapi.Dependency{pluginapi.Server("bridge")} }}}
	a := permApp(t, "", bridge, calendar)
	log, broken := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "broken")
	shortAppWait(t)
	if p := setupAbout(t, a, "bridge-app"); p != nil {
		t.Fatalf("a setup problem with nothing using it: %+v", p)
	}
	x := writePrompt(t, a, "standup", "autonomator.servers: [calendar]\n")
	addApp(t, a, "bridge-app", "[ -e '"+log+"' ] && [ ! -e '"+broken+"' ]\n", "echo >> '"+log+"'\n", false)
	if p := setupAbout(t, a, "bridge-app"); p == nil || !strings.Contains(p.Fix, "apps trust bridge-app") || p.Hook != "standup" || !p.Review {
		t.Fatalf("an untrusted app isn't setup, opening the review of what needs it: %+v", p)
	}
	d, _ := a.FindExternalApp("bridge-app")
	if err := a.Trust(ExternalAppInstallation(d)); err != nil {
		t.Fatal(err)
	}
	if p := setupAbout(t, a, "bridge-app"); p != nil {
		t.Fatalf("a closed app holds up setup, though a run opens it: %+v", p)
	}

	set := func(key, value string) {
		t.Helper()
		if _, err := (settings.Store{Path: a.Layout.Config(), Extra: x.Settings()}).Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	set("routines.standup.enabled", "false")
	told(t, a)
	keepAppOpen(a, "bridge-app")
	if n := starts(log); n != 0 {
		t.Fatalf("opened for a routine that's off: %d", n)
	}
	set("routines.standup.enabled", "true")
	a = a.reloaded(t)
	x, _ = a.InstalledAutomation("standup")
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	touch(t, broken)
	keepAppOpen(a, "bridge-app")
	if n := starts(log); n != 1 {
		t.Fatalf("started %d times", n)
	}
	retryingAppsSoon(t)
	triedByTheDispatcher(t, a, a.graph.externalApp("bridge-app").keeper, func() bool { return starts(log) >= 3 })
	var saying int
	for _, r := range judgedStatus(t, a, time.Now()).Reasons {
		if strings.Contains(r.Text, "can't keep bridge-app open") {
			saying++
		}
	}
	if saying != 1 {
		t.Fatalf("an app that couldn't be kept open, tried again and again, is %d problems, not one", saying)
	}
	set("apps.keep-open", "false")
	tried := starts(log)
	told(t, a)
	keepAppOpen(a, "bridge-app")
	if n := starts(log); n != tried {
		t.Fatalf("opened with apps.keep-open off: %d", n)
	}
	if problemSaying(judgedStatus(t, a, time.Now()).Reasons, "can't keep bridge-app open") != nil {
		t.Fatal("still a problem once nothing tries again")
	}

	_ = os.Remove(broken)
	_ = os.Remove(log)
	src := t.TempDir()
	writeExe(t, src, "prog", "true\n")
	desc := filepath.Join(src, "routine.yaml")
	if err := os.WriteFile(desc, []byte("executable: ./prog\nwrites: false\nneeds: [bridge-app]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeAdd(a, "backup", desc); err != nil {
		t.Fatal(err)
	}
	backup, _ := a.InstalledAutomation("backup")
	if err := a.Trust(backup); err != nil {
		t.Fatal(err)
	}
	startDaemon(t, a, "backup")
	if err := <-byDaemon(a, "backup", true); err != nil || starts(log) != 1 {
		t.Fatalf("a run didn't open the app it needs first: %v, %d starts", err, starts(log))
	}
	if _, err := a.Delete(Apps, "bridge-app"); err == nil || !strings.Contains(err.Error(), "needed by backup, standup") {
		t.Fatalf("deleted an app in use: %v", err)
	}
	if err := os.WriteFile(backup.Path(), []byte("needs: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	if _, err := a.Delete(Apps, "bridge-app"); err == nil || !strings.Contains(err.Error(), "needed by standup:") {
		t.Fatalf("an automation that doesn't load still needs what it needed: %v", err)
	}
}

func TestWhatKeepsAnAppFromOpening(t *testing.T) {
	a := testApp(t)
	marker := filepath.Join(t.TempDir(), "running")
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [cal-app]\n", "true\n")
	addOnEvents(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	hook, err := a.InstalledAutomation("brief")
	if err != nil {
		t.Fatal(err)
	}
	about := func() problem.Problem {
		t.Helper()
		if err := sensedNow(a, func(ctx context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
			m, err := readApp(ctx, a, a.graph.externalApp("cal-app"), false)
			return []Mutation{m}, err
		}); err != nil {
			t.Fatal(err)
		}
		ps := a.Assess(hook).Problems()
		if len(ps) != 1 {
			return problem.Problem{What: said.T("none")}
		}
		return ps[0]
	}
	for _, c := range []struct {
		name, text, fix string
		change          func()
	}{
		{"missing", "the app cal-app isn't installed", "autono apps add cal-app --from <folder>/app.yaml", func() {}},
		{"untrusted", "the app cal-app isn't trusted (not trusted yet)", "autono apps trust cal-app",
			func() { addApp(t, a, "cal-app", "[ -e '"+marker+"' ]\n", "true\n", false) }},
		{"untrusted, opened by hand", "the app cal-app isn't trusted (not trusted yet)", "autono apps trust cal-app",
			func() { touch(t, marker) }},
		{"trusted, not running", "the app cal-app isn't running", "autono apps open cal-app", func() {
			_ = os.Remove(marker)
			d, _ := a.FindExternalApp("cal-app")
			if err := a.Trust(ExternalAppInstallation(d)); err != nil {
				t.Fatal(err)
			}
		}},
		{"running", "none", "", func() { touch(t, marker) }},
	} {
		c.change()
		a = a.reloaded(t)
		p := about()
		if p.What.String() != c.text || !strings.HasSuffix(p.Fix.String(), c.fix) {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
	if ps := statustree.Unmet([]statustree.Node{keep(a.graph, newExternalApp("nowhere"))}); len(ps) != 1 || ps[0].What.String() != "the app nowhere isn't installed" {
		t.Errorf("a program's missing app: %+v", ps)
	}
}

func TestAShippedAppIsInstalledWhenFirstNeeded(t *testing.T) {
	root := t.TempDir()
	tmpl := filepath.Join(root, "apps", "imcp")
	appFolder(t, tmpl, "true\n", "true\n")
	if err := os.WriteFile(filepath.Join(tmpl, "template.yaml"), []byte("description: iMCP\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := product.TemplatesDir
	product.TemplatesDir = root
	t.Cleanup(func() { product.TemplatesDir = was })
	a := testApp(t)
	if p := blocking(keep(a.graph, newExternalApp("imcp"))); p != nil {
		t.Fatalf("an app its template installs is unmet: %+v", p)
	}
	if err := a.installShipped(context.Background(), "imcp"); err != nil {
		t.Fatal(err)
	}
	recs, err := a.installStore().Load()
	if _, p := a.graph.externalApp("imcp").state(); err != nil || p != nil || recs.Installs["imcp"].Template != "apps/imcp" {
		t.Fatalf("not installed, trusted and recorded: %+v %+v %v", p, recs.Installs, err)
	}
}

func TestTrustingAProgramTrustsTheAppItNeeds(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "cal-app", "exit 1\n", "true\n", false)
	src := t.TempDir()
	writeExe(t, src, "prog", "true\n")
	desc := filepath.Join(src, "routine.yaml")
	if err := os.WriteFile(desc, []byte("executable: ./prog\nwrites: false\nneeds: [cal-app]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Add(context.Background(), "sync", desc, false); err != nil {
		t.Fatal(err)
	}
	x, _ := a.InstalledAutomation("sync")
	r, err := a.ReviewTrust(x)
	v := reviewOf(t, a, x, r)
	if err != nil || !slices.Equal(r.Also, []string{"app cal-app"}) || len(v.Dependencies) != 1 || !v.Dependencies[0].TrustedToo || v.Dependencies[0].App.Start.Checksum == "" {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := a.ApplyTrust(x, r, false); err != nil {
		t.Fatal(err)
	}
	if v := ok(a.AppView("cal-app"))(t); !v.Trusted {
		t.Fatalf("the app it needs isn't trusted: %+v", v.Problems)
	}
}

func TestAnUntrustedAppItNeedsAsksForAReview(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "cal-app", "exit 1\n", "true\n", false)
	x := trustedProgram(t, a, "sync", "needs: [cal-app]\n", "true\n")
	if v := viewOf(t, a, x); v.Trusted || !v.Actions.Has("turn-on") || problemSaying(v.Problems, "the app cal-app isn't trusted") == nil {
		t.Fatalf("a plain Turn On would trust cal-app unseen: %+v", v)
	}
	if r, err := a.ReviewTrust(x); err != nil || r.Trusted || len(reviewOf(t, a, x, r).Dependencies) != 1 || !reviewOf(t, a, x, r).Dependencies[0].TrustedToo {
		t.Fatalf("its review says it may run for real: %v %+v", err, r)
	}
	d, _ := a.FindExternalApp("cal-app")
	if err := a.Trust(ExternalAppInstallation(d)); err != nil {
		t.Fatal(err)
	}
	if v := viewOf(t, a, x); !v.Trusted || v.Actions.Has("turn-on") {
		t.Fatalf("still asks for a review: %+v", v)
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func triedByTheDispatcher(t *testing.T, a *App, c *Actuator, until func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	d := &dispatch.Dispatcher{Ctx: ctx, Missed: func(dispatch.Due, time.Duration) {}, Run: func(ctx context.Context, due dispatch.Due) error {
		_, err := a.graph.runOwn(ctx, c, c.hook, due)
		return err
	}}
	d.Submit(ctx, dispatch.Due{Occurrence: occurrence.At(c.Name(), occurrence.OnEvent, time.Now()), Staleness: dispatch.NeverStale, Parallel: true})
	eventually(t, c.Name()+" wasn't tried again", until)
	cancel()
	d.Wait()
}

func shortAppWait(t *testing.T) {
	wait, poll := appWait, appPoll
	appWait, appPoll = 50*time.Millisecond, time.Millisecond
	t.Cleanup(func() { appWait, appPoll = wait, poll })
}

func TestARunningScriptThatAnswersNeitherYesNorNoIsAnError(t *testing.T) {
	a := testApp(t)
	log := filepath.Join(t.TempDir(), "started")
	addApp(t, a, "cal-app", "exit 3\n", "echo >> '"+log+"'\n", true)
	if err := a.graph.loop.apply(&appsClaimed{ID: "x", By: "x", Use: []string{"cal-app"}}); err != nil {
		t.Fatal(err)
	}
	e := a.graph.externalApp("cal-app")
	if _, err := a.graph.runOwn(context.Background(), e.keeper, e.keeper.hook, dispatch.Due{}); err == nil || !strings.Contains(err.Error(), "neither 0 (running) nor 1") || starts(log) != 0 {
		t.Fatalf("opened on a broken answer: %v, %d starts", err, starts(log))
	}
	d, _ := a.FindExternalApp("cal-app")
	if v := ok(a.AppView(d.Name()))(t); v.Running || v.RunningError == "" {
		t.Fatalf("reported as an answer: %+v", v)
	}
}

func TestAProblemIsSaidOnceWhateverPathsLeadToIt(t *testing.T) {
	imcp := pluginapi.Plugin{Name: "imcp", Dependencies: []pluginapi.Dependency{pluginapi.App("mail")}, InProcess: &pluginapi.InProcess{Serve: serving("imcp")}}
	a := permApp(t, "", imcp)
	w := addStream(t, a, "mail-watch", "executable: ./watch\nmode: live\nneeds: [mail]\n", "true\n")
	addOnEvents(t, a, "triage", "hook.prompt", "---\nautonomator.on: {stream: mail-watch}\nautonomator.servers: [imcp]\nautonomator.outcome: {done: Triaged, nothingToDo: []}\n---\nTriage.\n", "")
	said := func() []string {
		t.Helper()
		hook, err := a.InstalledAutomation("triage")
		if err != nil {
			t.Fatal(err)
		}
		a.LoadInstallations()
		var out []string
		for _, p := range statustree.Unmet(ok(a.graph.automationNamed(hook.Name()))(t).Below()) {
			out = append(out, p.What.String())
		}
		return out
	}
	if got := said(); !slices.Equal(got, []string{"the app mail isn't installed"}) {
		t.Fatalf("one app on two paths: %q", got)
	}
	if err := a.SetEnabled(StreamInstallation(w), false); err != nil {
		t.Fatal(err)
	}
	a.LoadInstallations()
	if got := said(); !slices.Equal(got, []string{"the app mail isn't installed", "the stream mail-watch is paused"}) {
		t.Fatalf("a paused stream's own list: %q", got)
	}
}

func TestAnUntrustedAppBehindAPausedStreamAsksForTurningOn(t *testing.T) {
	a := testApp(t)
	w := addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [cal-app]\n", "true\n")
	addOnEvents(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	addApp(t, a, "cal-app", "true\n", "true\n", false)
	if err := a.SetEnabled(StreamInstallation(w), false); err != nil {
		t.Fatal(err)
	}
	a.LoadInstallations()
	hook, err := a.InstalledAutomation("brief")
	if err != nil {
		t.Fatal(err)
	}
	if v := viewOf(t, a, hook); v.Trusted || !v.Actions.Has("turn-on") || problemSaying(v.Problems, "the app cal-app isn't trusted") == nil {
		t.Fatalf("a plain Turn On would trust the app behind its paused stream unseen: %+v", v)
	}
	if v := ok(a.StreamView("cal"))(t); v.Trusted || problemSaying(v.Problems, "the app cal-app isn't trusted") == nil {
		t.Fatalf("the paused stream doesn't say what isn't trusted behind it: %+v", v.Problems)
	}
	if ok(a.graph.automationNamed(hook.Name()))(t).isOn() {
		t.Fatal("the keeper sees it trusted and on")
	}
}

func TestAnAppNotLoadedYetIsntTrustedOrAsked(t *testing.T) {
	a := testApp(t)
	asked := filepath.Join(t.TempDir(), "asked")
	appFolder(t, filepath.Join(a.Layout.Apps(), "late-app"), "echo >> '"+asked+"'\n", "true\n")
	if v := ok(a.AppView("late-app"))(t); v.Trusted || problemSaying(v.Problems, "the app late-app isn't loaded yet") == nil || starts(asked) != 0 {
		t.Fatalf("an app the daemon hasn't loaded is shown as usable, or its running script ran: %+v, %d runs", v, starts(asked))
	}
	src := t.TempDir()
	writeExe(t, src, "watch", "true\n")
	desc := filepath.Join(src, streams.File)
	if err := os.WriteFile(desc, []byte("mode: live\nexecutable: ./watch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeStream(a, "late-stream", desc); err != nil {
		t.Fatal(err)
	}
	if v := ok(a.StreamView("late-stream"))(t); v.Trusted || problemSaying(v.Problems, "the stream late-stream isn't loaded yet") == nil {
		t.Fatalf("a stream the daemon hasn't loaded is shown as trusted: %+v", v)
	}
}

func TestTheRunningDaemonOpensTheAppsItKeepsOpenAndLeavesTheRest(t *testing.T) {
	a := testApp(t)
	shortAppWait(t)
	log := filepath.Join(t.TempDir(), "started")
	addApp(t, a, "notes-app", "[ -e '"+log+"' ]\n", "echo >> '"+log+"'\n", true)
	addApp(t, a, "other-app", "false\n", "true\n", true)
	src := t.TempDir()
	writeExe(t, src, "prog", "true\n")
	desc := filepath.Join(src, "routine.yaml")
	never := fmt.Sprintf("0 %d * * *", time.Now().Add(12*time.Hour).Hour())
	if err := os.WriteFile(desc, []byte("executable: ./prog\nwrites: false\nschedule: \""+never+"\"\nneeds: [notes-app]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeAdd(a, "backup", desc); err != nil {
		t.Fatal(err)
	}
	backup, _ := a.InstalledAutomation("backup")
	if err := a.Trust(backup); err != nil {
		t.Fatal(err)
	}
	setEnabled(t, a, "backup", true)
	startDaemon(t, a, "backup")
	waitUntil(t, "the app it keeps open opened", func() bool { return starts(log) == 1 })
	time.Sleep(200 * time.Millisecond)
	if n := starts(log); n != 1 {
		t.Fatalf("opened %d times", n)
	}
	if r := a.graph.externalApp("other-app").keeper.hook.LastRun(); r != nil {
		t.Fatalf("an app nothing keeps open had a run: %+v", r)
	}
}

func TestARunNeedingAnAppThatWontStartStartsItOnce(t *testing.T) {
	a := testApp(t)
	shortAppWait(t)
	log := filepath.Join(t.TempDir(), "started")
	addApp(t, a, "bridge-app", "false\n", "echo >> '"+log+"'\nexit 1\n", true)
	src := t.TempDir()
	writeExe(t, src, "prog", "true\n")
	desc := filepath.Join(src, "routine.yaml")
	if err := os.WriteFile(desc, []byte("executable: ./prog\nwrites: false\nneeds: [bridge-app]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeAdd(a, "backup", desc); err != nil {
		t.Fatal(err)
	}
	backup, _ := a.InstalledAutomation("backup")
	if err := a.Trust(backup); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ChangeSetting("apps.keep-open", "false", false); err != nil {
		t.Fatal(err)
	}
	startDaemon(t, a, "backup")
	if err := <-byDaemon(a, "backup", true); err == nil || !strings.Contains(err.Error(), "bridge-app") {
		t.Fatalf("a run went on without the app it needs: %v", err)
	}
	if n := starts(log); n != 1 {
		t.Fatalf("one run's claim started the app %d times", n)
	}
}
