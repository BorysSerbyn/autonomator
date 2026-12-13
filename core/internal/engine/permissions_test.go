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

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type fakeOS struct {
	mu     sync.Mutex
	states map[string]permissions.Status
	asked  []string
}

func fakePermissions(t *testing.T, states map[string]permissions.Status) *fakeOS {
	f := &fakeOS{states: states}
	check, canRequest, request, pane := checkPermission, canRequestPermission, requestPermission, permissionPane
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
	requestPermission = func(name string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, name)
		f.states[name] = permissions.Granted
	}
	permissionPane = func(name string) (string, string) { return "in Settings > " + name, "x-test:" + name }
	t.Cleanup(func() {
		checkPermission, canRequestPermission, requestPermission, permissionPane = check, canRequest, request, pane
	})
	return f
}

func (f *fakeOS) set(name string, s permissions.Status) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[name] = s
}

func permApp(t *testing.T, config string, plugins ...pluginapi.Plugin) *App {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := Load(path, plugins, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *App) reloaded(t *testing.T) *App {
	t.Helper()
	b, err := Load(a.Layout.Config(), a.builtin, a.Plugins.Secrets)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func problemsAbout(rd Readiness) map[string]problem.Problem {
	out := map[string]problem.Problem{}
	for _, p := range rd.Problems {
		if permission, ok := p.About.(Permission); ok {
			out[permission.id] = p
		}
	}
	return out
}

func TestRequestPermission(t *testing.T) {
	fake := fakePermissions(t, map[string]permissions.Status{"input-monitoring": permissions.Missing, "full-disk-access": permissions.Unknown})
	a := testApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := a.RequestPermission(ctx, "keyboard", time.Now()); err == nil {
		t.Fatal("an unknown permission")
	}
	out, err := a.RequestPermission(ctx, "input-monitoring", time.Now())
	if err != nil || out.Asked || !strings.Contains(out.Why.String(), "scheduler isn't running") || out.SettingsURL != "x-test:input-monitoring" {
		t.Fatalf("no scheduler: %+v %v", out, err)
	}
	if err := runstatus.Heartbeat(a.Layout.RunStatus(), time.Now(), time.Minute); err != nil {
		t.Fatal(err)
	}
	go servePermissionRequests(ctx, a, newPipeline(context.Background(), a, nil), func() (*App, error) { return a, nil }, newFollower(newWaker()))
	out, err = a.RequestPermission(ctx, "input-monitoring", time.Now())
	if err != nil || !out.Asked || out.State != permissions.Granted {
		t.Fatalf("asked: %+v %v", out, err)
	}
	if !slices.Equal(fake.asked, []string{"input-monitoring"}) {
		t.Fatalf("the OS was asked for %v", fake.asked)
	}
	out, err = a.RequestPermission(ctx, "full-disk-access", time.Now())
	if err != nil || out.Asked || out.Why.String() != "no way to ask" {
		t.Fatalf("one the OS can't be asked for: %+v %v", out, err)
	}
}

func reasonTexts(t *testing.T, a *App) (*runstatus.Status, []string) {
	t.Helper()
	if err := a.SyncStatus(time.Now()); err != nil {
		t.Fatal(err)
	}
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range s.Reasons {
		out = append(out, r.Text+r.Says.String())
	}
	return s, out
}

func TestAPermissionAddedLaterAsksForNoTrust(t *testing.T) {
	fakePermissions(t, map[string]permissions.Status{})
	a := permApp(t, "mcpServers:\n  cal:\n    command: /bin/true\n    permissions: [calendars]\n")
	x := writePrompt(t, a, "agenda", "autonomator.servers: [cal]\n")
	if why, _ := a.Untrusted(x); !why.IsZero() {
		t.Fatalf("not trusted: %s", why)
	}
	_ = os.WriteFile(a.Layout.Config(), []byte("mcpServers:\n  cal:\n    command: /bin/true\n    permissions: [calendars, contacts]\n"), 0o600)
	b := a.reloaded(t)
	x, _ = b.Runnable("agenda")
	if why, _ := b.Untrusted(x); !why.IsZero() {
		t.Fatalf("a permission added after asks for trust again: %q", why)
	}
}

func TestAStreamFollowsItsPermission(t *testing.T) {
	fake := fakePermissions(t, map[string]permissions.Status{"input-monitoring": permissions.Missing})
	a := testApp(t)
	addStream(t, a, "keys", "executable: ./watch\nmode: poll\ninterval: 5s\npermissions: [input-monitoring]\n", "true\n")
	addOnEvents(t, a, "on-key", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: keys}\n", "true\n")
	addOnEvents(t, a, "say-hi", "routine.yaml", "executable: ./act\nwrites: false\non: {stream: keys}\n", "true\n")
	e := newPipeline(context.Background(), a, func() (*App, error) { return a, nil })
	recordDependencies(a, e, time.Now())
	running := func() bool {
		t.Helper()
		runs, err := streamRuns(a, daemonPass(t, a).listening)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(runs, func(r streams.Run) bool { return r.Stream.Name == "keys" })
	}
	if running() {
		t.Fatal("started without its permission")
	}
	x, _ := a.Runnable("on-key")
	if probs := problemsAbout(a.Assess(x)); probs["input-monitoring"].Text().String() != "its stream keys needs the Input Monitoring permission, which isn't allowed for Autonomator" {
		t.Fatalf("the hook's problem: %+v", probs)
	}
	setups := statusOf(t, a, time.Now())
	if ps := setups["on-key"].Problems; setups["on-key"].Stream != "keys" || len(ps) != 1 || ps[0].Stream != "keys" ||
		ps[0].Text != "keys needs the Input Monitoring permission, which isn't allowed for Autonomator" {
		t.Fatalf("run status: %+v", setups["on-key"])
	}

	fake.set("input-monitoring", permissions.Granted)
	recordDependencies(a, e, time.Now())
	if !running() {
		t.Fatal("not started once granted")
	}
	if _, reasons := reasonTexts(t, a); len(reasons) != 0 {
		t.Fatalf("granted: %v", reasons)
	}
	before := time.Now().Add(time.Millisecond)
	record(a, occurrence.At("on-key", occurrence.OnEvent, before), runstatus.Run{
		StartedAt: before, FinishedAt: &before, Outcome: runstatus.OutcomeFailed, Reason: "not allowed to listen"})
	keyboard := errors.New("its stream ended: can't listen to the keyboard")
	failStream(t, e, a, "keys", keyboard)
	failing := "its stream keys is failing: " + keyboard.Error()
	s, reasons := reasonTexts(t, a)
	if !slices.Equal(reasons, []string{"on-key failed", "keys is failing: " + keyboard.Error() + " (on-key and say-hi listen to it)"}) || s.Reasons[1].Stream != "keys" || s.Reasons[1].Hook != "" {
		t.Fatalf("failing: %q", reasons)
	}
	if probs := a.Assess(x).Problems; len(probs) != 1 || probs[0].Text().String() != failing || x.problemOf(probs[0]).Stream == "" {
		t.Fatalf("the hook's problems: %+v", probs)
	}

	fake.set("input-monitoring", permissions.Missing)
	recordDependencies(a, e, time.Now())
	s, reasons = reasonTexts(t, a)
	if len(reasons) != 1 || reasons[0] != "keys needs the Input Monitoring permission, which isn't allowed for Autonomator (on-key and say-hi listen to it)" || s.Health != runstatus.HealthError {
		t.Fatalf("taken away: %s %q", s.Health, reasons)
	}
	if st, _ := streams.LoadState(a.Layout.StreamState()); st.Streams["keys"].Error != "" {
		t.Fatalf("the stream's error stayed: %q", st.Streams["keys"].Error)
	}

	fake.set("input-monitoring", permissions.Granted)
	recordDependencies(a, e, time.Now())
	s, reasons = reasonTexts(t, a)
	if len(reasons) != 0 || s.Health != runstatus.HealthOK {
		t.Fatalf("given back: %s %q", s.Health, reasons)
	}
	for _, h := range s.Entries {
		if h.Health != runstatus.HealthNone || h.Summary != "Permissions changed; waiting for events" {
			t.Errorf("%s: %s %q, want neutral", h.Name, h.Health, h.Summary)
		}
	}
	if last := s.LastRun("on-key"); last == nil || last.Outcome != runstatus.OutcomeFailed || last.Reason != "not allowed to listen" {
		t.Fatalf("its last run: %+v", last)
	}
}

func TestWhatAPromptsToolsNeedIsSaidToBeItsOwn(t *testing.T) {
	fakePermissions(t, map[string]permissions.Status{"calendars": permissions.Missing})
	cal := pluginapi.Plugin{Name: "cal", Dependencies: []pluginapi.Dependency{pluginapi.Permission("calendars").ForTools("events")},
		InProcess: &pluginapi.InProcess{Serve: func(pluginapi.Host) (*sdk.Server, error) { return nil, nil }}}
	a := permApp(t, "", cal)
	x := writePrompt(t, a, "agenda", "autonomator.servers: [cal]\ntools: [events]\n")
	v := x.View(a, nil, time.Now())
	var by [][]string
	for _, row := range v.Dependencies {
		if row.Permission != nil {
			by = append(by, sayAll(row.By))
		}
	}
	if len(by) != 1 || !slices.Equal(by[0], []string{"it"}) {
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
