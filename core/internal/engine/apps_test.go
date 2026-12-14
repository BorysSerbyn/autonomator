//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
	path := filepath.Join(dir, store.AppFile)
	if err := os.WriteFile(path, []byte("running: ./running\nstart: ./start\nstop: ./stop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func addApp(t *testing.T, a *App, name, running, start string, trusted bool) {
	t.Helper()
	if _, err := a.AddExternalApp(store.Writers(), name, appFolder(t, t.TempDir(), running, start), false); err != nil {
		t.Fatal(err)
	}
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

func appStep(t *testing.T, a *App) *SetupStepFacts {
	t.Helper()
	out, err := a.Setup()
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range out.Steps {
		if st.Step == StepApp {
			return &st
		}
	}
	return nil
}

func TestTheSchedulerKeepsAppsOpen(t *testing.T) {
	bridge := pluginapi.Plugin{Name: "bridge", Dependencies: []pluginapi.Dependency{pluginapi.App("bridge-app")}, InProcess: &pluginapi.InProcess{Serve: serving("bridge")}}
	calendar := pluginapi.Plugin{Name: "calendar", InProcess: &pluginapi.InProcess{Serve: serving("calendar"),
		Dependencies: func(pluginapi.Host) []pluginapi.Dependency { return []pluginapi.Dependency{pluginapi.Server("bridge")} }}}
	a := permApp(t, "", bridge, calendar)
	log, broken := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "broken")
	shortAppWait(t)
	step := func(state, command string) {
		t.Helper()
		st := appStep(t, a)
		if st == nil {
			t.Fatal("no app step")
		}
		commands := []string{st.Fix.String()}
		for _, ac := range st.Actions {
			commands = append(commands, strings.Join(append([]string{ac.Name, ac.Of, ac.Subject}, ac.Flags...), " "))
		}
		if st.Title != "Keep bridge-app running" || st.Subject != "bridge-app" || st.State != state ||
			!slices.Equal(st.Who, []string{"standup"}) || command != "" && !strings.Contains(strings.Join(commands, "\n"), command) {
			t.Fatalf("setup: %+v", st)
		}
	}
	if st := appStep(t, a); st != nil {
		t.Fatalf("a step with nothing using it: %+v", st)
	}
	x := writePrompt(t, a, "standup", "autonomator.servers: [calendar]\n")
	step("missing", "autono apps add bridge-app")
	addApp(t, a, "bridge-app", "[ -e '"+log+"' ] && [ ! -e '"+broken+"' ]\n", "echo >> '"+log+"'\n", false)
	step("untrusted", "review apps bridge-app")
	d, _ := a.FindExternalApp("bridge-app")
	if err := a.Trust(ExternalAppInstallation(d)); err != nil {
		t.Fatal(err)
	}
	step("closed", "open apps bridge-app")
	if st := appStep(t, a); !st.Done {
		t.Fatalf("a closed app holds up setup, though a run opens it: %+v", st)
	}

	set := func(key, value string) {
		t.Helper()
		if _, err := (settings.Store{Path: a.Layout.Config(), Extra: x.Settings()}).Set(key, value); err != nil {
			t.Fatal(err)
		}
	}
	set("routines.standup.enabled", "false")
	k := &appKeeper{}
	now := time.Now()
	k.keep(context.Background(), a.reloaded(t), now)
	if n := starts(log); n != 0 {
		t.Fatalf("opened for a routine that's off: %d", n)
	}
	set("routines.standup.enabled", "true")
	a = a.reloaded(t)
	x, _ = a.Runnable("standup")
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	touch(t, broken)
	k.keep(context.Background(), a, now)
	k.keep(context.Background(), a, now.Add(time.Minute))
	if n := starts(log); n != 1 {
		t.Fatalf("started %d times, or tried again at once", n)
	}
	k.keep(context.Background(), a, now.Add(appRetry))
	if n := starts(log); n != 2 {
		t.Fatalf("didn't try again: %d", n)
	}
	set("apps.keep-open", "false")
	k.keep(context.Background(), a.reloaded(t), now.Add(3*appRetry))
	if n := starts(log); n != 2 {
		t.Fatalf("opened with apps.keep-open off: %d", n)
	}

	_ = os.Remove(broken)
	_ = os.Remove(log)
	src := t.TempDir()
	writeExe(t, src, "prog", "true\n")
	desc := filepath.Join(src, "routine.yaml")
	if err := os.WriteFile(desc, []byte("executable: ./prog\nwrites: false\nneeds: [bridge-app]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeAdd(a, "backup", desc, false); err != nil {
		t.Fatal(err)
	}
	backup, _ := a.Runnable("backup")
	if err := a.Trust(backup); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), backup, RunOptions{DryRun: true}); err != nil || starts(log) != 1 {
		t.Fatalf("a run didn't open the app it needs first: %v, %d starts", err, starts(log))
	}
	if _, err := a.Delete(store.Writers(), Apps, "bridge-app"); err == nil || !strings.Contains(err.Error(), "needed by backup, standup") {
		t.Fatalf("deleted an app in use: %v", err)
	}
}

func TestWhatKeepsAnAppFromOpening(t *testing.T) {
	a := testApp(t)
	marker := filepath.Join(t.TempDir(), "running")
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [cal-app]\n", "true\n")
	addOnEvents(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	hook, err := a.Runnable("brief")
	if err != nil {
		t.Fatal(err)
	}
	about := func() problem.Problem {
		t.Helper()
		ps := a.Assess(hook).Problems
		if len(ps) != 1 {
			return problem.Problem{What: said.T("none")}
		}
		return ps[0]
	}
	for _, c := range []struct {
		name, text, fix string
		change          func()
	}{
		{"missing", "its stream cal needs the app cal-app, which isn't installed", "autono apps add cal-app --from <folder>/app.yaml", func() {}},
		{"untrusted", "its stream cal needs the app cal-app, which isn't trusted (not trusted yet)", "autono automations trust brief (it trusts cal-app too)",
			func() { addApp(t, a, "cal-app", "[ -e '"+marker+"' ]\n", "true\n", false) }},
		{"untrusted, opened by hand", "its stream cal needs the app cal-app, which isn't trusted (not trusted yet)", "autono automations trust brief (it trusts cal-app too)",
			func() { touch(t, marker) }},
		{"trusted, not running", "its stream cal needs cal-app running", "autono apps open cal-app", func() {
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
		if p.Text().String() != c.text || !strings.HasSuffix(p.Fix.String(), c.fix) || c.fix != "" && hook.problemOf(p).Stream == "" {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
	if ps := (Dependencies{{ExternalApp{"nowhere"}, false}}).Unmet(a); len(ps) != 1 || ps[0].Text().String() != "it needs the app nowhere, which isn't installed" {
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
	if p := (ExternalApp{"imcp"}).Unmet(a, false); p != nil {
		t.Fatalf("an app its template installs is unmet: %+v", p)
	}
	if _, _, err := (ExternalApp{"imcp"}).Resolve(context.Background(), a, false, claim{}); err != nil {
		t.Fatal(err)
	}
	recs, err := a.installStore().Load()
	if _, p, _ := (ExternalApp{"imcp"}).state(a); err != nil || p != nil || recs.Installs["imcp"].Template != "apps/imcp" {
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
	if _, _, err := a.Add(context.Background(), store.Writers(), "sync", desc, false); err != nil {
		t.Fatal(err)
	}
	x, _ := a.Runnable("sync")
	r, err := a.ReviewTrust(x)
	v := x.ReviewView(a, r)
	if err != nil || !slices.Equal(r.Also, []string{"app cal-app"}) || len(v.Dependencies) != 1 || !v.Dependencies[0].TrustedToo || v.Dependencies[0].App.Start.Checksum == "" {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := a.ApplyTrust(x, r, false); err != nil {
		t.Fatal(err)
	}
	if why := a.AppView("cal-app").Untrusted; !why.IsZero() {
		t.Fatalf("the app it needs isn't trusted: %s", why)
	}
}

func TestAnUntrustedAppItNeedsAsksForAReview(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "cal-app", "exit 1\n", "true\n", false)
	x := trustedProgram(t, a, "sync", "needs: [cal-app]\n", "true\n")
	if v := x.View(a, &runstatus.Status{}, time.Now()); v.Trusted || !v.Actions.Has("turn-on") || !strings.Contains(v.Untrusted.String(), "cal-app") {
		t.Fatalf("a plain Turn On would trust cal-app unseen: %+v", v)
	}
	if r, err := a.ReviewTrust(x); err != nil || r.Trusted || len(x.ReviewView(a, r).Dependencies) != 1 || !x.ReviewView(a, r).Dependencies[0].TrustedToo {
		t.Fatalf("its review says it may run for real: %v %+v", err, r)
	}
	d, _ := a.FindExternalApp("cal-app")
	if err := a.Trust(ExternalAppInstallation(d)); err != nil {
		t.Fatal(err)
	}
	if v := x.View(a, &runstatus.Status{}, time.Now()); !v.Trusted || v.Actions.Has("turn-on") {
		t.Fatalf("still asks for a review: %+v", v)
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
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
	if err := a.OpenExternalApp(context.Background(), "cal-app"); err == nil || !strings.Contains(err.Error(), "neither 0 (running) nor 1") || starts(log) != 0 {
		t.Fatalf("opened on a broken answer: %v, %d starts", err, starts(log))
	}
	d, _ := a.FindExternalApp("cal-app")
	if v := (ExternalApp{d.Name}).View(a); v.Running || v.RunningError == "" {
		t.Fatalf("reported as an answer: %+v", v)
	}
}

func TestAnAppWhoseRunningScriptDoesntAnswerIsLeftInSetup(t *testing.T) {
	bridge := pluginapi.Plugin{Name: "bridge", Dependencies: []pluginapi.Dependency{pluginapi.App("bridge-app")}, InProcess: &pluginapi.InProcess{Serve: serving("bridge")}}
	a := permApp(t, "", bridge)
	writePrompt(t, a, "standup", "autonomator.servers: [bridge]\n")
	addApp(t, a, "bridge-app", "exit 3\n", "true\n", true)
	if st := appStep(t, a); st == nil || st.Done || st.State != "broken" || !strings.Contains(st.Why.String(), "neither 0 (running) nor 1") {
		t.Fatalf("an app no one can tell is running counted as ready: %+v", st)
	}
}

func TestAProblemIsSpokenFromItsPaths(t *testing.T) {
	imcp := pluginapi.Plugin{Name: "imcp", Dependencies: []pluginapi.Dependency{pluginapi.App("mail")}, InProcess: &pluginapi.InProcess{Serve: serving("imcp")}}
	a := permApp(t, "", imcp)
	w := addStream(t, a, "mail-watch", "executable: ./watch\nmode: live\nneeds: [mail]\n", "true\n")
	addOnEvents(t, a, "triage", "hook.prompt", "---\nautonomator.on: {stream: mail-watch}\nautonomator.servers: [imcp]\nautonomator.outcome: {done: Triaged, nothingToDo: []}\n---\nTriage.\n", "")
	said := func() []string {
		t.Helper()
		hook, err := a.Runnable("triage")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range hook.Dependencies(a).Unmet(a) {
			out = append(out, p.Text().String())
		}
		return out
	}
	if got := said(); !slices.Equal(got, []string{"its plugin imcp and its stream mail-watch need the app mail, which isn't installed"}) {
		t.Fatalf("one app on two paths: %q", got)
	}
	if err := a.SetEnabled(StreamInstallation(w), false); err != nil {
		t.Fatal(err)
	}
	if got := said(); !slices.Equal(got, []string{"its plugin imcp needs the app mail, which isn't installed", "its stream mail-watch is paused"}) {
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
	hook, err := a.Runnable("brief")
	if err != nil {
		t.Fatal(err)
	}
	if v := hook.View(a, &runstatus.Status{}, time.Now()); v.Trusted || !v.Actions.Has("turn-on") || !strings.Contains(v.Untrusted.String(), "cal-app") {
		t.Fatalf("a plain Turn On would trust the app behind its paused stream unseen: %+v", v)
	}
	_, steps, err := a.runnableSteps(nil)
	if err != nil || len(steps) != 1 || !strings.Contains(steps[0].Why.String(), "cal-app") || a.isOn(hook) {
		t.Fatalf("setup and the keeper see it trusted and on: %+v %v", steps, err)
	}
}
