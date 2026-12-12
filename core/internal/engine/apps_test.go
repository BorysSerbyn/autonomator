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

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/trust"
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
	path := filepath.Join(dir, apps.DescriptionFile)
	if err := os.WriteFile(path, []byte("running: ./running\nstart: ./start\nstop: ./stop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func addApp(t *testing.T, a *App, name, running, start string, trusted bool) {
	t.Helper()
	d, err := a.AddExternalApp(name, appFolder(t, t.TempDir(), running, start), false)
	if err != nil {
		t.Fatal(err)
	}
	if trusted {
		if err := a.Trust(ExternalAppInstallation(d)); err != nil {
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

func appStep(t *testing.T, a *App) *SetupStep {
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
	bridge := pluginapi.Plugin{Name: "bridge", Apps: []pluginapi.App{{Name: "bridge-app"}}, InProcess: &pluginapi.InProcess{Serve: serving("bridge")}}
	calendar := pluginapi.Plugin{Name: "calendar", InProcess: &pluginapi.InProcess{Serve: serving("calendar"),
		Uses: func(pluginapi.Host) []string { return []string{"bridge"} }}}
	a := permApp(t, "", bridge, calendar)
	log, broken := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "broken")
	shortAppWait(t)
	step := func(status, command string) {
		t.Helper()
		st := appStep(t, a)
		if st == nil || st.Title != "Keep bridge-app running" || st.Subject != "bridge-app" || st.Status != status ||
			command != "" && (len(st.Commands) == 0 || !strings.Contains(st.Commands[0], command)) {
			t.Fatalf("setup: %+v", st)
		}
	}
	if st := appStep(t, a); st != nil {
		t.Fatalf("a step with nothing using it: %+v", st)
	}
	x := writePrompt(t, a, "standup", "autonomator.servers: [calendar]\n")
	step("Not installed; used by standup", "apps add bridge-app")
	addApp(t, a, "bridge-app", "[ -e '"+log+"' ] && [ ! -e '"+broken+"' ]\n", "echo >> '"+log+"'\n", false)
	step("Not trusted; used by standup", "apps trust bridge-app --yes")
	d, _ := a.FindExternalApp("bridge-app")
	if err := a.Trust(ExternalAppInstallation(d)); err != nil {
		t.Fatal(err)
	}
	step("Not running; used by standup", "apps open bridge-app")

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
	x, _ = a.Find("standup")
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
	desc := filepath.Join(src, programs.DescriptionFile)
	if err := os.WriteFile(desc, []byte("executable: ./prog\nwrites: false\nneeds: [bridge-app]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := programs.In(a.Layout.Programs()).Add("backup", desc, false); err != nil {
		t.Fatal(err)
	}
	backup, _ := a.Find("backup")
	if err := a.Trust(backup); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), backup, RunOptions{DryRun: true}); err != nil || starts(log) != 1 {
		t.Fatalf("a run didn't open the app it needs first: %v, %d starts", err, starts(log))
	}
	if _, err := a.Delete(GroupApps, "bridge-app"); err == nil || !strings.Contains(err.Error(), "needed by backup, standup") {
		t.Fatalf("deleted an app in use: %v", err)
	}
}

func TestWhatKeepsAnAppFromOpening(t *testing.T) {
	a := testApp(t)
	marker := filepath.Join(t.TempDir(), "running")
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [cal-app]\n", "true\n")
	addHook(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	hook, err := a.FindHook("brief")
	if err != nil {
		t.Fatal(err)
	}
	about := func() problem.Problem {
		t.Helper()
		all, action := hook.walk(a)
		ps := append(hook.problems(a, action), unmetIn(a, all)...)
		if len(ps) != 1 {
			return problem.Problem{Text: "none"}
		}
		return ps[0]
	}
	for _, c := range []struct {
		name, text, fix string
		change          func()
	}{
		{"missing", "its stream cal needs the app cal-app, which isn't installed", "apps add cal-app --from <folder>/app.yaml", func() {}},
		{"untrusted", "its stream cal needs the app cal-app, which isn't trusted (not trusted yet)", "apps trust cal-app",
			func() { addApp(t, a, "cal-app", "[ -e '"+marker+"' ]\n", "true\n", false) }},
		{"untrusted, opened by hand", "its stream cal needs the app cal-app, which isn't trusted (not trusted yet)", "apps trust cal-app",
			func() { touch(t, marker) }},
		{"trusted, not running", "its stream cal needs cal-app running", "apps open cal-app", func() {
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
		if p.Text != c.text || !strings.HasSuffix(p.Fix, c.fix) || c.fix != "" && hook.aboutStream(p) == "" {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
	if ps := (Dependencies{{ExternalApp{"nowhere"}, false}}).Unmet(a); len(ps) != 1 || ps[0].Text != "it needs the app nowhere, which isn't installed" {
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
	if _, state, why := a.appState("imcp"); err != nil || state != appReady || recs.Installs["imcp"].Template != "apps/imcp" {
		t.Fatalf("not installed, trusted and recorded: %v %s %+v %v", state, why, recs.Installs, err)
	}
}

func TestTrustingAProgramTrustsTheAppItNeeds(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "cal-app", "exit 1\n", "true\n", false)
	src := t.TempDir()
	writeExe(t, src, "prog", "true\n")
	desc := filepath.Join(src, programs.DescriptionFile)
	if err := os.WriteFile(desc, []byte("executable: ./prog\nwrites: false\nneeds: [cal-app]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddProgram("sync", desc, false); err != nil {
		t.Fatal(err)
	}
	x, _ := a.Find("sync")
	r, err := a.ReviewTrust(x)
	if err != nil || !slices.Equal(r.Out.Also, []string{"app cal-app"}) || len(r.Out.AlsoApps) != 1 || r.Out.AlsoApps[0].Start.Checksum == "" {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err := a.ApplyTrust(x, r, false); err != nil {
		t.Fatal(err)
	}
	d, _ := a.FindExternalApp("cal-app")
	if why, _, _ := a.TrustProblem(ExternalAppInstallation(d)); why != "" {
		t.Fatalf("the app it needs isn't trusted: %s", why)
	}
}

func TestAnUntrustedAppItNeedsAsksForAReview(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "cal-app", "exit 1\n", "true\n", false)
	x := trustedProgram(t, a, "sync", "needs: [cal-app]\n", "true\n")
	if v := x.View(a, &runstatus.Status{}, time.Now()); v.Trusted || !v.TurnOn || !strings.Contains(v.Untrusted, "cal-app") {
		t.Fatalf("a plain Turn On would trust cal-app unseen: %+v", v)
	}
	if r, err := a.ReviewTrust(x); err != nil || r.Out.Trusted || len(r.Out.AlsoApps) != 1 {
		t.Fatalf("its review says it may run for real: %v %+v", err, r)
	}
	d, _ := a.FindExternalApp("cal-app")
	if err := a.Trust(ExternalAppInstallation(d)); err != nil {
		t.Fatal(err)
	}
	if v := x.View(a, &runstatus.Status{}, time.Now()); !v.Trusted || v.TurnOn {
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

func TestAnAppNamingItsProcessGetsARunningScriptAndStaysTrusted(t *testing.T) {
	a := testApp(t)
	former := "description: Photos\nprocess: Photos  # its process\nstart: ./start\nstop: ./stop\n"
	for _, name := range []string{"albums", "photos"} {
		dir := filepath.Join(a.Layout.Apps(), name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		writeExe(t, dir, "start", "true\n")
		writeExe(t, dir, "stop", "true\n")
		if err := os.WriteFile(filepath.Join(dir, apps.DescriptionFile), []byte(former), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeExe(t, filepath.Join(a.Layout.Apps(), "albums"), "running", "true\n")
	dir := filepath.Join(a.Layout.Apps(), "photos")
	start, _ := programs.Checksum(filepath.Join(dir, "start"))
	stop, _ := programs.Checksum(filepath.Join(dir, "stop"))
	was := trust.Approval{ExternalApp: &trust.ExternalApp{Start: start, Stop: stop, Description: programs.ChecksumText(former)}}
	if err := a.trustStore().Trust(map[string]trust.Approval{"photos": was}, time.Now()); err != nil {
		t.Fatal(err)
	}

	a = a.reloaded(t)
	d, err := a.FindExternalApp("photos")
	if err != nil {
		t.Fatal(err)
	}
	script, _ := os.ReadFile(d.Running)
	if d.Source != "description: Photos\nrunning: ./running\nstart: ./start\nstop: ./stop\n" || !strings.Contains(string(script), "pgrep -x 'Photos'") {
		t.Fatalf("not turned into a running script: %q, %q", d.Source, script)
	}
	if why, _, err := a.TrustProblem(ExternalAppInstallation(d)); why != "" || err != nil {
		t.Fatalf("no longer trusted: %s %v", why, err)
	}
}

func TestARunningScriptThatAnswersNeitherYesNorNoIsAnError(t *testing.T) {
	a := testApp(t)
	log := filepath.Join(t.TempDir(), "started")
	addApp(t, a, "cal-app", "exit 3\n", "echo >> '"+log+"'\n", true)
	if err := a.OpenExternalApp(context.Background(), "cal-app"); err == nil || !strings.Contains(err.Error(), "neither 0 (running) nor 1") || starts(log) != 0 {
		t.Fatalf("opened on a broken answer: %v, %d starts", err, starts(log))
	}
	d, _ := a.FindExternalApp("cal-app")
	if v := a.AppView(d.Name); v.Running || v.RunningError == "" {
		t.Fatalf("reported as an answer: %+v", v)
	}
}

func TestAProblemIsSpokenFromItsPaths(t *testing.T) {
	imcp := pluginapi.Plugin{Name: "imcp", Apps: []pluginapi.App{{Name: "mail"}}, InProcess: &pluginapi.InProcess{Serve: serving("imcp")}}
	a := permApp(t, "", imcp)
	w := addStream(t, a, "mail-watch", "executable: ./watch\nmode: live\nneeds: [mail]\n", "true\n")
	addHook(t, a, "triage", "hook.prompt", "---\nautonomator.on: {stream: mail-watch}\nautonomator.servers: [imcp]\nautonomator.outcome: {done: Triaged, nothingToDo: []}\n---\nTriage.\n", "")
	said := func() []string {
		t.Helper()
		hook, err := a.FindHook("triage")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range hook.Dependencies(a).Unmet(a) {
			out = append(out, p.Text)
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
	addHook(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	addApp(t, a, "cal-app", "true\n", "true\n", false)
	if err := a.SetEnabled(StreamInstallation(w), false); err != nil {
		t.Fatal(err)
	}
	hook, err := a.FindHook("brief")
	if err != nil {
		t.Fatal(err)
	}
	if !a.needsTurnOn(hook, hook.Dependencies(a).walk(a)) {
		t.Fatal("a trusted hook doesn't need turning on while an app behind its paused stream is untrusted")
	}
}
