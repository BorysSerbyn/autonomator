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
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func appFolder(t *testing.T, dir, process, start string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeExe(t, dir, "start", start)
	writeExe(t, dir, "stop", "true\n")
	path := filepath.Join(dir, apps.DescriptionFile)
	if err := os.WriteFile(path, []byte("process: "+process+"\nstart: ./start\nstop: ./stop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func addApp(t *testing.T, a *App, name, process, start string, trusted bool) {
	t.Helper()
	d, err := a.AddExternalApp(name, appFolder(t, t.TempDir(), process, start), false)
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
	bridge := pluginapi.Plugin{Name: "bridge", Needs: []pluginapi.AppDependency{{App: "bridge-app"}}, InProcess: &pluginapi.InProcess{Serve: serving("bridge")}}
	calendar := pluginapi.Plugin{Name: "calendar", InProcess: &pluginapi.InProcess{Serve: serving("calendar"),
		Uses: func(pluginapi.Host) []string { return []string{"bridge"} }}}
	a := permApp(t, "", bridge, calendar)
	log := filepath.Join(t.TempDir(), "started")
	broken := false
	a.Processes = apps.Processes{Wait: 10 * time.Millisecond, Running: func(p string) bool {
		_, err := os.Stat(log)
		return p == "Bridge" && err == nil && !broken
	}}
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
	addApp(t, a, "bridge-app", "Bridge", "echo >> '"+log+"'\n", false)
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
	broken = true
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

	broken = false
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
	running := map[string]bool{}
	a.Processes = apps.Processes{Running: func(p string) bool { return running[p] }}
	addStream(t, a, "cal", "executable: ./watch\nmode: live\nneeds: [cal-app]\n", "true\n")
	addHook(t, a, "brief", "hook.yaml", recordingHook, "true\n")
	hook, err := a.FindHook("brief")
	if err != nil {
		t.Fatal(err)
	}
	about := func() problem.Problem {
		t.Helper()
		ps := append(hook.problems(a), unmetOf(a, hook)...)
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
			func() { addApp(t, a, "cal-app", "Cal", "true\n", false) }},
		{"untrusted, opened by hand", "its stream cal needs the app cal-app, which isn't trusted (not trusted yet)", "apps trust cal-app",
			func() { running["Cal"] = true }},
		{"trusted, not running", "its stream cal needs cal-app running", "apps open cal-app", func() {
			running["Cal"] = false
			d, _ := a.FindExternalApp("cal-app")
			if err := a.Trust(ExternalAppInstallation(d)); err != nil {
				t.Fatal(err)
			}
		}},
		{"running", "none", "", func() { running["Cal"] = true }},
	} {
		c.change()
		p := about()
		if p.Text != c.text || !strings.HasSuffix(p.Fix, c.fix) || c.fix != "" && p.Stream != "cal" {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
	if ps := unmet(a, []Dependency{NeedsApp{"nowhere"}}); len(ps) != 1 || ps[0].Text != "it needs the app nowhere, which isn't installed" {
		t.Errorf("a program's missing app: %+v", ps)
	}
}

func TestAShippedAppIsInstalledWhenFirstNeeded(t *testing.T) {
	root := t.TempDir()
	tmpl := filepath.Join(root, "apps", "imcp")
	appFolder(t, tmpl, "iMCP", "true\n")
	if err := os.WriteFile(filepath.Join(tmpl, "template.yaml"), []byte("description: iMCP\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := product.TemplatesDir
	product.TemplatesDir = root
	t.Cleanup(func() { product.TemplatesDir = was })
	a := testApp(t)
	a.Processes = apps.Processes{Running: func(string) bool { return true }}
	if p := (NeedsApp{"imcp"}).Unmet(a); p != nil {
		t.Fatalf("an app its template installs is unmet: %+v", p)
	}
	if _, _, err := (NeedsApp{"imcp"}).Resolve(context.Background(), a, claim{}); err != nil {
		t.Fatal(err)
	}
	recs, err := a.installStore().Load()
	if _, state, why := a.appState("imcp"); err != nil || state != appReady || recs.Installs["imcp"].Template != "apps/imcp" {
		t.Fatalf("not installed, trusted and recorded: %v %s %+v %v", state, why, recs.Installs, err)
	}
}

func TestTrustingAProgramTrustsTheAppItNeeds(t *testing.T) {
	a := testApp(t)
	addApp(t, a, "cal-app", "Cal", "true\n", false)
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
	a.Processes = apps.Processes{Running: func(string) bool { return false }}
	addApp(t, a, "cal-app", "Cal", "true\n", false)
	x := trustedProgram(t, a, "sync", "needs: [cal-app]\n", "true\n")
	if v := a.HookView(x, &runstatus.Status{}); v.Trusted || !v.TurnOn || !strings.Contains(v.Untrusted, "cal-app") {
		t.Fatalf("a plain Turn On would trust cal-app unseen: %+v", v)
	}
	if r, err := a.ReviewTrust(x); err != nil || r.Out.Trusted || len(r.Out.AlsoApps) != 1 {
		t.Fatalf("its review says it may run for real: %v %+v", err, r)
	}
	d, _ := a.FindExternalApp("cal-app")
	if err := a.Trust(ExternalAppInstallation(d)); err != nil {
		t.Fatal(err)
	}
	if v := a.HookView(x, &runstatus.Status{}); !v.Trusted || v.TurnOn {
		t.Fatalf("still asks for a review: %+v", v)
	}
}
