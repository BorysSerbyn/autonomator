// Package enginetest has what tests of the engine and its commands share: a
// config with routines run by a fake model backend, and a memory secret store.
package enginetest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// Secrets is the secret store tests use instead of the system's.
var Secrets = secrets.NewMemory()

// Load loads the app for the config at cfg with Secrets and NoApps.
func Load(t *testing.T, cfg string, plugins ...pluginapi.Plugin) *engine.App {
	t.Helper()
	a, err := engine.Load(cfg, plugins, Secrets)
	if err != nil {
		t.Fatal(err)
	}
	a.Plugins.Apps = NoApps
	return a
}

// NoApps never finds nor opens an app: tests never look for or open a real
// one.
var NoApps = plugins.Apps{Running: func(string) bool { return false }, Open: func(string) error { return errors.New("tests don't open apps") }}

// Set sets a setting in the config at cfg.
func Set(t *testing.T, cfg, key, value string, extra ...settings.Setting) {
	t.Helper()
	if _, err := (settings.Store{Path: cfg, Extra: extra}).Set(key, value); err != nil {
		t.Fatal(err)
	}
}

// Backend stands in for the model: each routine's run blocks until its gate
// opens (or the run is cancelled), then reports done.
type Backend struct {
	Gates map[string]chan struct{}
	// Jobs, if set, gets each job the backend runs.
	Jobs chan<- llm.Job
	// SessionID, if set, makes it a backend that picks a kept session's ID
	// itself (llm.SessionPicker), and reports this one.
	SessionID string
	// KilledErr, if set, is what a cancelled run returns instead of the
	// context's error, as an agent CLI killed with it does ("signal: killed").
	KilledErr error
}

// Name implements llm.Backend.
func (*Backend) Name() string { return "fake" }

// PicksSessionID implements llm.SessionPicker.
func (b *Backend) PicksSessionID() bool { return b.SessionID != "" }

// Run implements llm.Backend.
func (b *Backend) Run(ctx context.Context, j llm.Job) (*llm.Output, error) {
	if g := b.Gates[j.Name]; g != nil {
		select {
		case <-g:
		case <-ctx.Done():
			if b.KilledErr != nil {
				return nil, b.KilledErr
			}
			return nil, ctx.Err()
		}
	}
	if b.Jobs != nil {
		b.Jobs <- j
	}
	for _, tool := range j.Tools { // report done, as a routine would
		if tool.Name == "report_outcome" {
			if _, err := tool.Call(ctx, map[string]any{"outcome": "done"}); err != nil {
				return nil, err
			}
		}
	}
	out := &llm.Output{Text: "ok"}
	if j.SaveSession {
		out.SessionID = j.SessionID
		if b.SessionID != "" {
			out.SessionID = b.SessionID
		}
	}
	return out, nil
}

// UseBackend makes the claude-code backend run with r for the test. Its
// plan usage can't be read (runs go ahead) unless the test sets it with
// UsePlanUsage.
func UseBackend(t *testing.T, r llm.Runner) {
	UnreadablePlanUsage()
	t.Cleanup(registry.ReplaceForTests(claudecode.Name, func(e llm.Env) llm.Backend {
		return &testBackend{Backend: claudecode.New(e), runner: r}
	}))
}

// UsePlanUsage makes the claude-code backend's /usage report limits.
func UsePlanUsage(limits ...usage.Limit) {
	planUsage = func() ([]usage.Limit, error) { return limits, nil }
}

// UnreadablePlanUsage makes the claude-code backend's /usage unreadable.
func UnreadablePlanUsage() {
	planUsage = func() ([]usage.Limit, error) { return nil, usage.Unreadable("no Claude plan in tests") }
}

// planUsage is what the test backend's /usage reports.
var planUsage func() ([]usage.Limit, error)

// testBackend is claude-code, ready, running with runner.
type testBackend struct {
	llm.Backend
	runner llm.Runner
}

func (b *testBackend) New() (llm.Runner, error)                       { return b.runner, nil }
func (*testBackend) Ready() (string, string)                          { return "", "" }
func (*testBackend) PlanUsage(context.Context) ([]usage.Limit, error) { return planUsage() }

// Fixture is a config with routines (name → concurrency) run by a Backend
// with gates, on the claude-code backend.
func Fixture(t *testing.T, routinesByConcurrency map[string]string, gates map[string]chan struct{}) (*engine.App, *routines.Set) {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	Set(t, cfg, "llm.backend", "claude-code")
	dir := routines.Dir(filepath.Dir(cfg))
	_ = os.MkdirAll(dir, 0o700)
	for name, conc := range routinesByConcurrency {
		src := "---\nautonomator.outcome: {done: It went., nothingToDo: []}\nautonomator.concurrency: " + conc + "\n---\nGo. {{> memories}}\n"
		_ = os.WriteFile(filepath.Join(dir, name+".prompt"), []byte(src), 0o600)
	}
	UseBackend(t, &Backend{Gates: gates})
	a := Load(t, cfg)
	set, err := routines.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return a, set
}

// LastRun is a routine's last run in run status (nil when it has none).
func LastRun(a *engine.App, name string) *runstatus.Run {
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil {
		return nil
	}
	for _, r := range s.Routines {
		if r.Name == name {
			return r.LastRun
		}
	}
	return nil
}

// WaitOutcome waits until a routine's last run has the outcome.
func WaitOutcome(t *testing.T, a *engine.App, name string, want runstatus.Outcome) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if run := LastRun(a, name); run != nil && run.Outcome == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never became %s (last: %+v)", name, want, LastRun(a, name))
}

// Start runs a routine in the background; its error comes on the channel.
func Start(t *testing.T, a *engine.App, set *routines.Set, name string) chan error {
	t.Helper()
	r, err := set.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := a.Execute(context.Background(), set, r, engine.RunOptions{})
		done <- err
	}()
	return done
}

// AddProgram adds a program whose executable is a shell script with body
// (the description file is desc, naming ./prog), and trusts it unless the
// test says not to. Trust is first used before, so the LLM routines already
// there stay trusted.
func AddProgram(t *testing.T, a *engine.App, name, desc, body string, trusted bool) programs.Program {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "prog"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, programs.DescriptionFile)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.InitTrust(); err != nil {
		t.Fatal(err)
	}
	p, err := programs.In(a.Layout.Programs()).Add(name, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if trusted {
		x, err := a.Find(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Trust(x); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// RunNamed runs a routine of either kind in the background; its error comes
// on the channel.
func RunNamed(t *testing.T, a *engine.App, name string, o engine.RunOptions) chan error {
	t.Helper()
	x, err := a.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := a.Run(context.Background(), x, o)
		done <- err
	}()
	return done
}

// AddWatcher adds a watcher whose executable is a shell script with body
// (desc is its watcher.yaml, naming ./watch), and trusts it unless the test
// says not to.
func AddWatcher(t *testing.T, a *engine.App, name, desc, body string, trusted bool) watchers.Watcher {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "watch"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, watchers.DescriptionFile)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := watchers.In(a.Layout.Watchers()).Add(name, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if trusted {
		if err := a.Trust(engine.WatcherItem(w)); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// AddHook adds a hook from file (hook.prompt, a .prompt file, or
// hook.yaml, whose executable ./act is a shell script with body), and
// trusts it unless the test says not to. Trust is first used before, so the
// LLM routines already there stay trusted.
func AddHook(t *testing.T, a *engine.App, name, file, source, body string, trusted bool) hooks.Hook {
	t.Helper()
	src := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(src, "act"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(src, file)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.InitTrust(); err != nil {
		t.Fatal(err)
	}
	h, err := hooks.In(a.Layout.Hooks()).Add(name, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if trusted {
		x, err := a.FindHook(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Trust(x); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

// UpdateHook replaces a hook's file (and its executable ./act, with body)
// as `hooks update` does.
func UpdateHook(t *testing.T, a *engine.App, name, file, source, body string) {
	t.Helper()
	src := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(src, "act"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(src, file)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := hooks.In(a.Layout.Hooks()).Add(name, path, true); err != nil {
		t.Fatal(err)
	}
}

// UpdateWatcher replaces a watcher's copy (its ./watch with body) as
// `watchers update` does.
func UpdateWatcher(t *testing.T, a *engine.App, name, desc, body string) {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "watch"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, watchers.DescriptionFile)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := watchers.In(a.Layout.Watchers()).Add(name, path, true); err != nil {
		t.Fatal(err)
	}
}

// TurnOn records name as turned on at since with schedule, as the
// scheduler does: its schedule's occurrences since are its own.
func TurnOn(t *testing.T, a *engine.App, name, schedule string, since time.Time) {
	t.Helper()
	d := &dispatch.Dispatcher{Run: func(context.Context, dispatch.Due) {}, Missed: func(dispatch.Due, time.Duration) {},
		Now: func() time.Time { return since }}
	s := &scheduler.Scheduler{
		StatePath: a.Layout.SchedulerState(),
		Jobs: func() ([]scheduler.Job, error) {
			return []scheduler.Job{{Name: name, Schedule: schedule, Enabled: true, Window: 14 * 24 * time.Hour, StandsAlone: true}}, nil
		},
		Dispatcher: d,
		Now:        func() time.Time { return since },
	}
	if err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.Wait()
}
