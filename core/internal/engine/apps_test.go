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

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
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
	if _, err := a.Add(context.Background(), Apps, name, appFolder(t, t.TempDir(), running, start), false); err != nil {
		t.Fatal(err)
	}
	a.LoadInstallations()
	if trusted {
		x, err := a.find(Apps, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.TrustNow(x.Name()); err != nil {
			t.Fatal(err)
		}
	}
}

func starts(log string) int {
	b, _ := os.ReadFile(log)
	return strings.Count(string(b), "\n")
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
	a := permApp(t, "")
	log, broken := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "broken")
	shortAppWait(t)
	retryingAppsSoon(t)
	if p := setupAbout(t, a, "bridge-app"); p != nil {
		t.Fatalf("a setup problem with nothing using it: %+v", p)
	}
	addOnEvents(t, a, "standup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 9 * * *\"\nneeds: [bridge-app]\n", "true\n")
	addApp(t, a, "bridge-app", "[ -e '"+log+"' ] && [ ! -e '"+broken+"' ]\n", "echo >> '"+log+"'\n", false)
	if p := setupAbout(t, a, "bridge-app"); p == nil || !strings.Contains(p.Fix, "apps trust bridge-app") || p.Hook != "standup" || !p.Review {
		t.Fatalf("an untrusted app isn't setup, opening the review of what needs it: %+v", p)
	}
	if err := a.TrustNow("bridge-app"); err != nil {
		t.Fatal(err)
	}
	if p := setupAbout(t, a, "bridge-app"); p != nil {
		t.Fatalf("a closed app holds up setup, though a run opens it: %+v", p)
	}

	set := func(key, value string) {
		t.Helper()
		if _, err := a.SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}
	setEnabled(t, a, "standup", false)
	keepAppOpen(a, "bridge-app")
	if n := starts(log); n != 0 {
		t.Fatalf("opened for a routine that's off: %d", n)
	}
	setEnabled(t, a, "standup", true)
	a = a.reloaded(t)
	x, _ := a.InstalledAutomation("standup")
	if err := a.TrustNow(x.Name()); err != nil {
		t.Fatal(err)
	}
	touch(t, broken)
	keepAppOpen(a, "bridge-app")
	if n := starts(log); n != 1 {
		t.Fatalf("started %d times", n)
	}
	triedByTheDispatcher(t, a, a.graph.externalApp("bridge-app").keeper, func() bool { return starts(log) >= 3 })
	var saying int
	for _, r := range judgedStatus(t, a, time.Now()).Reaching() {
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
	if problemSaying(judgedStatus(t, a, time.Now()).Reaching(), "can't keep bridge-app open") != nil {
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
	if err := a.TrustNow(backup.Name()); err != nil {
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
		if err := sensedNow(a, a.graph.externalApp("cal-app"), a.graph.externalApp("cal-app").read); err != nil {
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
		{"trusted, not running", "the stream cal needs the app cal-app running, and it isn't", "autono apps open cal-app", func() {
			_ = os.Remove(marker)
			if err := a.TrustNow("cal-app"); err != nil {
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
	if ps := statustree.Unmet([]statustree.Node{needed(a, newExternalApp("nowhere"))}); len(ps) != 1 || ps[0].What.String() != "the app nowhere isn't installed" {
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
	if p := blocking(needed(a, newExternalApp("imcp"))); p != nil {
		t.Fatalf("an app its template installs is unmet: %+v", p)
	}
	if err := a.installShipped(context.Background(), "imcp"); err != nil {
		t.Fatal(err)
	}
	app := a.graph.externalApp("imcp")
	if _, p := app.trustedDefinition(); p != nil || app.template.Load() == nil || app.template.Load().Template != "apps/imcp" {
		t.Fatalf("not installed, trusted and recorded: %+v %+v", p, app.template.Load())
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
	if _, err := a.Add(context.Background(), Hooks, "sync", desc, false); err != nil {
		t.Fatal(err)
	}
	x, _ := a.InstalledAutomation("sync")
	r, err := a.ReviewTrust(x.Store(), x.Name())
	v := reviewed(t, a, x, r)
	if err != nil || !slices.Equal(r.Also, []string{"app cal-app"}) || len(v.Dependencies) != 1 || !v.Dependencies[0].TrustedToo || v.Dependencies[0].App.Start.Checksum == "" {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := a.ApplyTrust(x.Store(), x.Name(), r, false); err != nil {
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
	if r, err := a.ReviewTrust(x.Store(), x.Name()); err != nil || r.Trusted || len(reviewed(t, a, x, r).Dependencies) != 1 || !reviewed(t, a, x, r).Dependencies[0].TrustedToo {
		t.Fatalf("its review says it may run for real: %v %+v", err, r)
	}
	if err := a.TrustNow("cal-app"); err != nil {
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

func triedByTheDispatcher(t *testing.T, a *App, h *Hook, until func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	d := &dispatch.Dispatcher{Ctx: ctx, Missed: func(dispatch.Due, time.Duration) {}, Run: func(ctx context.Context, due dispatch.Due) error {
		err := a.graph.runOwn(ctx, h, due)
		return err
	}}
	d.Submit(ctx, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.OnEvent, time.Now()), Staleness: dispatch.NeverStale, Parallel: true})
	eventually(t, h.Name+" wasn't tried again", until)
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
	if err := a.graph.runOwn(context.Background(), e.keeper, dispatch.Due{}); err == nil || !strings.Contains(err.Error(), "neither 0 (running) nor 1") || starts(log) != 0 {
		t.Fatalf("opened on a broken answer: %v, %d starts", err, starts(log))
	}
	if v := ok(a.AppView("cal-app"))(t); v.Running || v.RunningError == "" {
		t.Fatalf("reported as an answer: %+v", v)
	}
}

func TestWhetherAnAppRunsHasOneAnswer(t *testing.T) {
	a := testApp(t)
	answer, asked := filepath.Join(t.TempDir(), "answer"), filepath.Join(t.TempDir(), "asked")
	addApp(t, a, "cal-app", "echo >> '"+asked+"'\nexit \"$(cat '"+answer+"')\"\n", "true\n", true)
	listed := func() AppFacts { t.Helper(); return ok(a.ListExternalApps())(t).Rows[0] }
	shown := func(code string) AppFacts {
		t.Helper()
		writeFile(t, answer, code)
		return ok(a.AppView("cal-app"))(t)
	}
	if v := listed(); starts(asked) != 0 || !strings.Contains(v.RunningError, "not checked") {
		t.Fatalf("listing ran its script %d times, and says %+v", starts(asked), v)
	}
	if v := shown("0"); !v.Running || v.RunningError != "" || starts(asked) != 1 {
		t.Fatalf("shown: %+v, asked %d times", v, starts(asked))
	}
	if v := listed(); !v.Running || starts(asked) != 1 {
		t.Fatalf("the list doesn't say what's known: %+v, asked %d times", v, starts(asked))
	}
	if v := shown("3"); !v.Running || v.RunningError != "" {
		t.Fatalf("one check that didn't answer lost the last answer: %+v", v)
	}
	kept := runningKept
	runningKept = 0
	t.Cleanup(func() { runningKept = kept })
	if v := shown("3"); v.RunningError == "" {
		t.Fatalf("it still doesn't answer, and that isn't said: %+v", v)
	}
	if v := shown("1"); v.Running || v.RunningError != "" {
		t.Fatalf("it answers again: %+v", v)
	}
}

func TestAProblemIsSaidOnceWhateverPathsLeadToIt(t *testing.T) {
	a := permApp(t, "")
	w := addStream(t, a, "mail-watch", "executable: ./watch\nmode: live\nneeds: [mail]\n", "true\n")
	addOnEvents(t, a, "triage", "hook.yaml", "executable: ./act\nwrites: false\non: {stream: mail-watch}\nneeds: [mail]\n", "true\n")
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
	if _, err := a.SetEnabled(Streams, w.Name(), false); err != nil {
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
	if _, err := a.SetEnabled(Streams, w.Name(), false); err != nil {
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
	if v, err := a.AppView("late-app"); err == nil || starts(asked) != 0 {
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
	if v, err := a.StreamView("late-stream"); err == nil {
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
	if err := a.TrustNow(backup.Name()); err != nil {
		t.Fatal(err)
	}
	setEnabled(t, a, "backup", true)
	startDaemon(t, a, "backup")
	waitUntil(t, "the app it keeps open opened", func() bool { return starts(log) == 1 })
	time.Sleep(200 * time.Millisecond)
	if n := starts(log); n != 1 {
		t.Fatalf("opened %d times", n)
	}
	if r := a.graph.externalApp("other-app").keeper.LastRun(); r != nil {
		t.Fatalf("an app nothing keeps open had a run: %+v", r)
	}
}

func TestARunNeedingAnAppKnownToBeDownStartsItOnce(t *testing.T) {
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
	if err := a.TrustNow(backup.Name()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ChangeSetting("apps.keep-open", "false", false); err != nil {
		t.Fatal(err)
	}
	startDaemon(t, a, "backup")
	if err := a.graph.loop.applyThenRun(context.Background(), &owned[*ExternalApp]{a.graph.externalApp("bridge-app"), found(runningRead{is: new(false)})}); err != nil {
		t.Fatal(err)
	}
	if err := <-byDaemon(a, "backup", true); err == nil || !strings.Contains(err.Error(), "bridge-app") {
		t.Fatalf("a run went on without the app it needs: %v", err)
	}
	if n := starts(log); n != 1 {
		t.Fatalf("one run's claim started the app %d times", n)
	}
}
