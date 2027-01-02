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
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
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
	if _, err := ownOf(a).Add(context.Background(), Apps, name, appFolder(t, t.TempDir(), running, start), false); err != nil {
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
	left, err := setupOf(a.graph)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range left.Problems {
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
		if _, err := asked(a).SetSetting(key, value); err != nil {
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
	triedByTheDispatcher(t, a.graph.externalApp("bridge-app").keeper, func() bool { return starts(log) >= 3 })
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
	if _, err := asked(a).Delete(Apps, "bridge-app"); err == nil || !strings.Contains(err.Error(), "needed by backup, standup") {
		t.Fatalf("deleted an app in use: %v", err)
	}
	if err := os.WriteFile(backup.Path(), []byte("needs: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	told(t, a)
	if _, err := asked(a).Delete(Apps, "bridge-app"); err == nil || !strings.Contains(err.Error(), "needed by standup:") {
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
	if p := statusNow(appWanted(a, "nowhere")).Red(); p == nil || p.What.String() != "the app nowhere isn't installed" {
		t.Errorf("a program's missing app: %+v", p)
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
	if p := statusNow(appWanted(a, "imcp")).Red(); p != nil {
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
	if _, err := ownOf(a).Add(context.Background(), Hooks, "sync", desc, false); err != nil {
		t.Fatal(err)
	}
	x, _ := a.InstalledAutomation("sync")
	r, err := asked(a).ReviewTrust(x.Store(), x.Name())
	v := reviewed(t, a, x, r)
	if err != nil || !slices.Equal(r.Also, []string{"app cal-app"}) || len(v.Dependencies) != 1 || !v.Dependencies[0].TrustedToo || v.Dependencies[0].App.Start.Checksum == "" {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := asked(a).ApplyTrust(x.Store(), x.Name(), r, OnlyTrust); err != nil {
		t.Fatal(err)
	}
	if v := ok(asked(a).AppView("cal-app"))(t); !v.Trusted {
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
	if r, err := asked(a).ReviewTrust(x.Store(), x.Name()); err != nil || r.Trusted || len(reviewed(t, a, x, r).Dependencies) != 1 || !reviewed(t, a, x, r).Dependencies[0].TrustedToo {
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

func triedByTheDispatcher(t *testing.T, h *looper.Hook, until func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	g := h.Of().(thing).tendedBy().g
	g.RunsUnder(ctx)
	defer g.RunsUnder(context.Background())
	g.inside().Fires(ctx, h)
	eventually(t, h.Name()+" wasn't tried again", until)
	cancel()
	g.Going.Wait()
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
	if err := a.graph.apply(&appsClaimed{use: []*ExternalApp{a.graph.externalApp("cal-app")}}); err != nil {
		t.Fatal(err)
	}
	e := a.graph.externalApp("cal-app")
	if err := actsOnItsGoal(a.graph, e); err == nil || !strings.Contains(err.Error(), "neither 0 (running) nor 1") || starts(log) != 0 {
		t.Fatalf("opened on a broken answer: %v, %d starts", err, starts(log))
	}
	if v := ok(asked(a).AppView("cal-app"))(t); v.Running || v.RunningError == "" {
		t.Fatalf("reported as an answer: %+v", v)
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
		for _, what := range whatsOf(statustree.AllRed(statusesBelow(ok(a.graph.automationNamed(hook.Name()))(t))...)) {
			out = append(out, what.String())
		}
		return out
	}
	if got := said(); !slices.Equal(got, []string{"the app mail isn't installed"}) {
		t.Fatalf("one app on two paths: %q", got)
	}
	if _, err := asked(a).SetEnabled(Streams, w.Name(), false); err != nil {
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
	if _, err := asked(a).SetEnabled(Streams, w.Name(), false); err != nil {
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
	if v := ok(asked(a).StreamView("cal"))(t); v.Trusted || problemSaying(v.Problems, "the app cal-app isn't trusted") == nil {
		t.Fatalf("the paused stream doesn't say what isn't trusted behind it: %+v", v.Problems)
	}
	if ok(a.graph.automationNamed(hook.Name()))(t).assess().isOn() {
		t.Fatal("the keeper sees it trusted and on")
	}
}

func TestAnAppNotLoadedYetIsntTrustedOrAsked(t *testing.T) {
	a := testApp(t)
	runs := filepath.Join(t.TempDir(), "asked")
	appFolder(t, filepath.Join(a.Layout.Apps(), "late-app"), "echo >> '"+runs+"'\n", "true\n")
	if v, err := asked(a).AppView("late-app"); err == nil || starts(runs) != 0 {
		t.Fatalf("an app the daemon hasn't loaded is shown as usable, or its running script ran: %+v, %d runs", v, starts(runs))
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
	if v, err := asked(a).StreamView("late-stream"); err == nil {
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
	if r := a.graph.externalApp("other-app").keeper.LastRan(); !r.IsZero() {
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
	if _, err := asked(a).ChangeSetting("apps.keep-open", "false", false); err != nil {
		t.Fatal(err)
	}
	startDaemon(t, a, "backup")
	if err := a.graph.appliesAndSettles(context.Background(), &changeOf[*ExternalApp]{a.graph.externalApp("bridge-app"), found(&runningRead{})}); err != nil {
		t.Fatal(err)
	}
	if err := <-byDaemon(a, "backup", true); err == nil || !strings.Contains(err.Error(), "bridge-app") {
		t.Fatalf("a run went on without the app it needs: %v", err)
	}
	if n := starts(log); n != 1 {
		t.Fatalf("one run's claim started the app %d times", n)
	}
}

func TestAnAppIsAskedOnlyByItsCheckWhetherItRuns(t *testing.T) {
	a := testApp(t)
	answer, ran := filepath.Join(t.TempDir(), "answer"), filepath.Join(t.TempDir(), "asked")
	addApp(t, a, "cal-app", "echo >> '"+ran+"'\nexit \"$(cat '"+answer+"')\"\n", "true\n", true)
	e := a.graph.externalApp("cal-app")
	checked := func(code string) error {
		t.Helper()
		writeFile(t, answer, code)
		return sensedNow(a, e, e.read)
	}
	says := func(running bool, unknown string) {
		t.Helper()
		times := starts(ran)
		v := ok(asked(a).AppView("cal-app"))(t)
		if v.Running != running || !strings.Contains(v.RunningError, unknown) || unknown == "" && v.RunningError != "" {
			t.Fatalf("shown as running %v, unknown %q", v.Running, v.RunningError)
		}
		if starts(ran) != times {
			t.Fatal("showing it ran its script")
		}
	}
	sets(a.graph, func(w looper.Write) { e.running.Store(w, nil) })
	says(false, "hasn't been checked yet")
	if err := checked("0"); err != nil {
		t.Fatal(err)
	}
	says(true, "")
	if err := checked("3"); err != nil {
		t.Fatalf("a check that doesn't answer, right after one that did: %v", err)
	}
	says(true, "")
	last := *e.running.Load()
	last.at = last.at.Add(-answerStands)
	sets(a.graph, func(w looper.Write) { e.running.Store(w, &last) })
	if err := checked("3"); err == nil {
		t.Fatal("it still hasn't answered, and nothing says so")
	}
	says(false, "neither 0 (running) nor 1")
	if err := checked("1"); err != nil {
		t.Fatal(err)
	}
	says(false, "")
}

func TestAnAppIsCheckedAsItsTrusted(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "cal-app", "true\n", "true\n", false)
	c := asked(a)
	if v := ok(c.AppView("cal-app"))(t); v.Running {
		t.Fatal("an app that isn't trusted shows as running, so its script ran")
	}
	r := ok(c.ReviewTrust(Apps, "cal-app"))(t)
	if _, err := c.ApplyTrust(Apps, "cal-app", r, OnlyTrust); err != nil {
		t.Fatal(err)
	}
	if v := ok(c.AppView("cal-app"))(t); !v.Running {
		t.Fatalf("just trusted, it shows as not running: %q", v.RunningError)
	}
}

func TestAnAppIsOpenedThoughItsRunningScriptDoesntAnswerOnce(t *testing.T) {
	a := testApp(t)
	d := t.TempDir()
	silent, up, log := filepath.Join(d, "silent"), filepath.Join(d, "up"), filepath.Join(d, "log")
	addApp(t, a, "cal-app", "if [ -f '"+silent+"' ]; then rm '"+silent+"'; exit 3; fi\n[ -f '"+up+"' ] || exit 1\n", "echo >> '"+log+"'\ntouch '"+up+"'\n", true)
	e := a.graph.externalApp("cal-app")
	sets(a.graph, func(w looper.Write) { e.running.Store(w, &runningRead{running: false, at: time.Now()}) })
	must(t, a.graph.apply(&appsClaimed{use: []*ExternalApp{e}}))
	writeFile(t, silent, "")
	if err := actsOnItsGoal(a.graph, e); err != nil || starts(log) != 1 {
		t.Errorf("started %d times: %v", starts(log), err)
	}
}

func TestAnEventRunsAsSoonAsTheAppThatsOpenedForItsStreamIsOpen(t *testing.T) {
	a, opened := testApp(t), filepath.Join(t.TempDir(), "opened")
	addApp(t, a, "shut", "sleep 0.2; [ -e '"+opened+"' ]\n", "sleep 0.3; touch '"+opened+"'\n", true)
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [shut]\n", `echo '{"id":"1","type":"meeting.started","data":{}}'; exec sleep 100`+"\n")
	addOnEvents(t, a, "notes", "program.yaml", recordingHook, "cat >> got.jsonl; [ -e '"+opened+"' ]\n")
	setEnabled(t, a, "notes", true)
	startDaemon(t, a, "notes")
	waitUntil(t, "its run, before the clock ticks, and all is heard", func() bool {
		last := a.graph.automation("notes").lastRun()
		return a.graph.theApp().heardAll.Load() != nil && last != nil && last.Outcome == runstatus.OutcomeSuccess
	})
	a.graph.Going.Wait()
	for _, n := range notificationsOf(t, a) {
		t.Errorf("it told %q", n.Title)
	}
}
