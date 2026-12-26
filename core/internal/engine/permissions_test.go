//go:build unix

package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type fakeOS struct {
	mu       sync.Mutex
	states   map[string]permissions.Status
	asked    []string
	unheeded bool
}

func fakePermissions(t *testing.T, states map[string]permissions.Status) *fakeOS {
	f := &fakeOS{states: states}
	check, canRequest, request, pane := checkPermission, canRequestPermission, askTheOSFor, permissionPane
	checkPermission = func(name string) permissions.Status {
		f.mu.Lock()
		defer f.mu.Unlock()
		if s, ok := f.states[name]; ok {
			return s
		}
		return permissions.Unsupported
	}
	canRequestPermission = func(name string) (bool, string) {
		if name == "full-disk-access" {
			return false, "no way to ask"
		}
		return true, ""
	}
	askTheOSFor = func(name string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, name)
		if !f.unheeded {
			f.states[name] = permissions.Granted
		}
	}
	permissionPane = func(name string) (string, string) { return "in Settings > " + name, "x-test:" + name }
	t.Cleanup(func() {
		checkPermission, canRequestPermission, askTheOSFor, permissionPane = check, canRequest, request, pane
	})
	return f
}

func (f *fakeOS) set(name string, s permissions.Status) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[name] = s
}

func permApp(t *testing.T, config string) *App {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	a := NewApp(LayoutOf(path), secrets.NewMemory())
	return withGraph(a)
}

func addPlugin(t *testing.T, a *App, name, source string) *Plugin {
	t.Helper()
	writeFile(t, Plugins.file(a.Layout, name), source)
	told(t, a)
	if err := ownOf(a).trustOne(Plugins, name); err != nil {
		t.Fatal(err)
	}
	return a.graph.pluginNamed(name)
}

func problemsAbout(rd readiness) map[string]problem.Problem {
	out := map[string]problem.Problem{}
	for _, p := range rd.Problems() {
		if permission, ok := p.On.(*Permission); ok {
			out[permission.id] = p
		}
	}
	return out
}

func TestRequestPermission(t *testing.T) {
	fake := fakePermissions(t, map[string]permissions.Status{"input-monitoring": permissions.Missing, "full-disk-access": permissions.Unknown})
	a := testApp(t)
	addOnEvents(t, a, "backup", "program.yaml", "executable: ./act\nwrites: false\nschedule: \"0 2 * * *\"\n", "true\n")
	startDaemon(t, a, "backup")
	ctx := context.Background()
	if _, err := NewClient(a.Layout).RequestPermission(ctx, "keyboard"); err == nil {
		t.Fatal("an unknown permission")
	}
	out, err := NewClient(a.Layout).RequestPermission(ctx, "input-monitoring")
	if err != nil || !out.Asked || out.State != permissions.Granted || out.SettingsURL != "x-test:input-monitoring" {
		t.Fatalf("asked: %+v %v", out, err)
	}
	if !slices.Equal(fake.asked, []string{"input-monitoring"}) {
		t.Fatalf("the OS was asked for %v", fake.asked)
	}
	out, err = NewClient(a.Layout).RequestPermission(ctx, "full-disk-access")
	if err != nil || out.Asked || out.Why.String() != "no way to ask" {
		t.Fatalf("one the OS can't be asked for: %+v %v", out, err)
	}
	fake.mu.Lock()
	fake.unheeded, fake.asked = true, nil
	fake.mu.Unlock()
	fake.set("accessibility", permissions.Missing)
	for range 2 {
		if out, err := NewClient(a.Layout).RequestPermission(ctx, "accessibility"); err != nil || !out.Asked || out.State != permissions.Missing {
			t.Fatalf("a prompt dismissed: %+v %v", out, err)
		}
	}
	if !slices.Equal(fake.asked, []string{"accessibility", "accessibility"}) {
		t.Fatalf("asking again while the first is followed asked the OS for %v", fake.asked)
	}
}

func reasonTexts(t *testing.T, a *App) (*runstatus.Snapshot, []string) {
	t.Helper()
	s := judgedStatus(t, a, time.Now())
	var out []string
	for _, r := range s.Reaching() {
		if strings.HasPrefix(r.Text, "Runs with api") {
			continue
		}
		out = append(out, r.Text)
	}
	return s, out
}

func TestAPermissionAddedLaterAsksForNoTrust(t *testing.T) {
	fakePermissions(t, map[string]permissions.Status{})
	a := testApp(t)
	addPlugin(t, a, "cal", "command: /bin/true\npermissions: [calendars]\n")
	x := writePrompt(t, a, "agenda", "autonomator.servers: [cal]\n")
	if why, _ := asked(a).Untrusted(x.Store(), x.Name()); !why.IsZero() {
		t.Fatalf("not trusted: %s", why)
	}
	addPlugin(t, a, "cal", "command: /bin/true\npermissions: [calendars, contacts]\n")
	b := a.reloaded(t)
	x, _ = b.InstalledAutomation("agenda")
	if why, _ := asked(b).Untrusted(x.Store(), x.Name()); !why.IsZero() {
		t.Fatalf("a permission added after asks for trust again: %q", why)
	}
}

func TestAStreamFollowsItsPermission(t *testing.T) {
	fake := fakePermissions(t, map[string]permissions.Status{"input-monitoring": permissions.Missing})
	a := testApp(t)
	addStream(t, a, "keys", "executable: ./watch\nmode: poll\ninterval: 5s\npermissions: [input-monitoring]\n", "true\n")
	addOnEvents(t, a, "on-key", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: keys}\n", "true\n")
	addOnEvents(t, a, "say-hi", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: keys}\n", "true\n")
	e := pipelineOf(t, a)
	permissionsRead(a)
	running := func() bool {
		t.Helper()
		runs := streamRuns(a, loaded(a).streamsHeard())
		return slices.ContainsFunc(runs, func(r streams.Run) bool { return r.Stream.Name == "keys" })
	}
	if running() {
		t.Fatal("started without its permission")
	}
	x, _ := a.InstalledAutomation("on-key")
	if probs := problemsAbout(a.Assess(x)); probs["input-monitoring"].What.String() != "the Input Monitoring permission isn't allowed for Autonomator" {
		t.Fatalf("the hook's problem: %+v", probs)
	}
	setups := statusOf(t, a, time.Now())
	if ps := setups["on-key"].Problems; setups["on-key"].Stream != "keys" || len(ps) != 1 ||
		ps[0].Text != "the Input Monitoring permission isn't allowed for Autonomator" {
		t.Fatalf("run status: %+v", setups["on-key"])
	}

	fake.set("input-monitoring", permissions.Granted)
	permissionsRead(a)
	if !running() {
		t.Fatal("not started once granted")
	}
	if _, reasons := reasonTexts(t, a); len(reasons) != 0 {
		t.Fatalf("granted: %v", reasons)
	}
	before := time.Now().Add(time.Millisecond)
	recordRun(a, occurrence.At("on-key", occurrence.OnEvent, before), runstatus.Run{
		StartedAt: before, FinishedAt: &before, Outcome: runstatus.OutcomeFailed, Reason: "not allowed to listen"})
	keyboard := errors.New("its stream ended: can't listen to the keyboard")
	failStream(t, e, "keys", keyboard)
	failing := "the stream keys is failing: " + keyboard.Error()
	s, reasons := reasonTexts(t, a)
	if !slices.Equal(reasons, []string{"on-key failed", failing}) || !slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool { return r.Text == failing && r.Stream == "keys" && r.Hook == "" }) {
		t.Fatalf("failing: %q", reasons)
	}
	if probs := a.Assess(x).Problems(); len(probs) != 1 || probs[0].What.String() != failing {
		t.Fatalf("the hook's problems: %+v", probs)
	}

	fake.set("input-monitoring", permissions.Missing)
	permissionsRead(a)
	s, reasons = reasonTexts(t, a)
	if !slices.Equal(reasons, []string{"on-key failed", failing, "the Input Monitoring permission isn't allowed for Autonomator"}) || s.Head().Status.Health != runstatus.HealthError {
		t.Fatalf("taken away: %s %q", s.Head().Status.Health, reasons)
	}

	fake.set("input-monitoring", permissions.Granted)
	permissionsRead(a)
	if _, reasons = reasonTexts(t, a); !slices.Equal(reasons, []string{"on-key failed", failing}) {
		t.Fatalf("given back: %q", reasons)
	}
	if err := asked(a).DismissStreamError("keys"); err != nil {
		t.Fatal(err)
	}
	if _, reasons = reasonTexts(t, a); !slices.Equal(reasons, []string{"on-key failed"}) {
		t.Fatalf("its error dismissed: %q", reasons)
	}
	if err := asked(a).DismissStreamError("keys"); err == nil {
		t.Fatal("dismissed nothing without saying so")
	}
}

func TestThePermissionAPromptsToolNeedsIsSaidToBeTheTools(t *testing.T) {
	fakePermissions(t, map[string]permissions.Status{"notifications": permissions.Missing})
	a := permApp(t, "")
	x := writePrompt(t, a, "agenda", "tools: [notify_me]\n")
	v := viewOf(t, a, x)
	var by [][]string
	for _, row := range v.Dependencies {
		if row.Permission != nil {
			by = append(by, sayAll(row.By))
		}
	}
	if len(by) != 1 || !slices.Equal(by[0], []string{"its tool notify_me"}) {
		t.Fatalf("by %+v", v.Dependencies)
	}
}

func sayAll(ts []said.Text) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.String()
	}
	return out
}

func permissionsRead(a *App) {
	_ = ranByHand(a.graph, a.graph.permissionSystem().checker)
	_ = a.graph.takeAll(context.Background())
}

func TestTheAppsNotificationsNeedTheirPermissionWhileTheyreOn(t *testing.T) {
	fakePermissions(t, map[string]permissions.Status{"notifications": permissions.Missing})
	for config, needed := range map[string]bool{"": true, "settings:\n  " + failureNotificationsSetting + ": false\n": false} {
		a := permApp(t, config)
		writePrompt(t, a, "agenda", "tools: [notify_me]\nschedule: \"0 9 * * *\"\n")
		setEnabled(t, a, "agenda", false)
		a = a.reloaded(t)
		permissionsRead(a)
		r := problemSaying(judgedStatus(t, a, time.Now()).Reaching(), "Notifications permission")
		if needed != (r != nil && r.Setup) {
			t.Fatalf("with %q: %+v", config, r)
		}
	}
}
