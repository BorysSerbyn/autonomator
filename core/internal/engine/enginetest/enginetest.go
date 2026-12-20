package enginetest

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/wire"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/clock"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

var Secrets secrets.Store = secrets.NewMemory()

var AssetName = update.AssetName

func init() { wire.Connect() }

func Load(t *testing.T, cfg string, plugins ...pluginapi.Plugin) *engine.App {
	t.Helper()
	a, err := engine.Load(cfg, plugins, Secrets)
	if err != nil {
		t.Fatal(err)
	}
	a.OwnState()
	return a
}

func Set(t *testing.T, cfg, key, value string, extra ...settings.Setting) {
	t.Helper()
	if _, err := (settings.Store{Path: cfg, Extra: extra}).Set(key, value); err != nil {
		t.Fatal(err)
	}
	if a, err := engine.Load(cfg, nil, Secrets); err == nil {
		told(t, a)
	}
}

type Backend struct {
	Gates     map[string]chan struct{}
	Jobs      chan<- llm.Job
	SessionID string
	KilledErr error
}

func (*Backend) Name() string { return "fake" }

func (b *Backend) PicksSessionID() bool { return b.SessionID != "" }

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
	for _, tool := range j.Tools {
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

func UseBackend(t *testing.T, r llm.Runner) {
	UnreadablePlanUsage()
	t.Cleanup(registry.ReplaceForTests(claudecode.Name, func(e llm.Env) llm.Backend {
		return &testBackend{Backend: claudecode.New(e), runner: r}
	}))
}

func UsePlanUsage(limits ...usage.Limit) {
	planUsage = func() ([]usage.Limit, error) { return limits, nil }
}

func UnreadablePlanUsage() {
	planUsage = func() ([]usage.Limit, error) { return nil, usage.Unreadable("no Claude plan in tests") }
}

var planUsage func() ([]usage.Limit, error)

type testBackend struct {
	llm.Backend
	runner llm.Runner
}

func (b *testBackend) New() (llm.Runner, error)                       { return b.runner, nil }
func (*testBackend) Ready() (said.Text, string)                       { return said.Text{}, "" }
func (*testBackend) PlanUsage(context.Context) ([]usage.Limit, error) { return planUsage() }

func Fixture(t *testing.T, hooksByConcurrency map[string]string, gates map[string]chan struct{}) *engine.App {
	t.Helper()
	return FixtureAt(t, filepath.Join(t.TempDir(), "config.yaml"), hooksByConcurrency, gates)
}

func FixtureAt(t *testing.T, cfg string, hooksByConcurrency map[string]string, gates map[string]chan struct{}) *engine.App {
	t.Helper()
	Set(t, cfg, "llm.backend", "claude-code")
	dir := engine.LayoutOf(cfg).Automations()
	for name, conc := range hooksByConcurrency {
		WritePrompt(t, dir, name, "---\nautonomator.outcome: {done: It went., nothingToDo: []}\nautonomator.concurrency: "+conc+"\n---\nGo. {{> memories}}\n")
	}
	UseBackend(t, &Backend{Gates: gates})
	a := Load(t, cfg)
	for name := range hooksByConcurrency {
		x, err := a.Installation(engine.Hooks, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Trust(x); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func LastRun(a *engine.App, name string) *runstatus.Run {
	f, err := a.RunFacts()
	if err != nil {
		return nil
	}
	return f.Ran(name).LastRun
}

func Record(t *testing.T, a *engine.App, name string, run runstatus.Run) {
	t.Helper()
	if err := a.Ran(name, run); err != nil {
		t.Fatal(err)
	}
}

func Notify(t *testing.T, a *engine.App, n notifications.Notification, at time.Time) notifications.Notification {
	t.Helper()
	n, err := a.Notify(n, at)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func WaitOutcome(t *testing.T, a *engine.App, name string, want runstatus.Outcome) {
	t.Helper()
	WaitRun(t, a, name, string(want), func(run runstatus.Run) bool { return run.Outcome == want })
}

func WaitRun(t *testing.T, a *engine.App, name, what string, done func(runstatus.Run) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if run := LastRun(a, name); run != nil && done(*run) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never became %s (last: %+v)", name, what, LastRun(a, name))
}

func WritePrompt(t *testing.T, storeDir, name, src string) string {
	t.Helper()
	dir := filepath.Join(storeDir, "prompts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".prompt")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func Start(t *testing.T, a *engine.App, name string) chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := a.Run(context.Background(), name, engine.RunOptions{})
		done <- err
	}()
	return done
}

func AddProgram(t *testing.T, a *engine.App, name, desc, body string, trusted bool) programs.Program {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "prog"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, automations.ProgramFile)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	return *addFrom(t, a, name, path, trusted).Program
}

func RunByDaemon(a *engine.App, name string) chan error {
	done := make(chan error, 1)
	go func() {
		_, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: name}, io.Discard)
		done <- err
	}()
	return done
}

func AddStream(t *testing.T, a *engine.App, name, desc, body string, trusted bool) streams.Definition {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "watch"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, streams.File)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	w := written(t, a.Layout.Streams(), name, path, streams.Parse, streams.Stage, streams.Write)
	w.File = w.At(filepath.Join(a.Layout.Streams(), name, streams.File))
	w.Executable = filepath.Join(a.Layout.Streams(), name, filepath.Base(w.Executable))
	told(t, a)
	if trusted {
		trust(t, a, engine.Streams, name)
	}
	return w
}

func AddHook(t *testing.T, a *engine.App, name, file, source, body string, trusted bool) automations.Definition {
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
	return addFrom(t, a, name, path, trusted)
}

func addFrom(t *testing.T, a *engine.App, name, path string, trusted bool) automations.Definition {
	t.Helper()
	written(t, a.Layout.Automations(), name, path, automations.Parse, automations.Stage, automations.Write)
	told(t, a)
	if trusted {
		trust(t, a, engine.Hooks, name)
	}
	h, err := automations.Read(automations.OnDisk, a.Layout.Automations(), name)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func trust(t *testing.T, a *engine.App, s engine.Store, name string) {
	t.Helper()
	x, err := a.Installation(s, name)
	if err == nil {
		err = a.Trust(x)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func written[D any](t *testing.T, dir, name, path string, parse func(name, path, source string) (D, error), stage func(dir string, d D) (string, error), write func(dir string, d D, staged string) error) D {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := parse(name, path, string(raw))
	if err != nil {
		t.Fatal(err)
	}
	staged, err := stage(dir, d)
	if err == nil {
		err = write(dir, d, staged)
	}
	if err != nil {
		t.Fatal(err)
	}
	return d
}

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
	written(t, a.Layout.Automations(), name, path, automations.Parse, automations.Stage, automations.Write)
	told(t, a)
}

func UpdateStream(t *testing.T, a *engine.App, name, desc, body string) {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "watch"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(src, streams.File)
	if err := os.WriteFile(path, []byte(desc), 0o600); err != nil {
		t.Fatal(err)
	}
	written(t, a.Layout.Streams(), name, path, streams.Parse, streams.Stage, streams.Write)
	told(t, a)
}

func told(t *testing.T, a *engine.App) {
	t.Helper()
	if err := a.Changed(); err != nil {
		t.Fatal(err)
	}
}

func TurnOn(t *testing.T, a *engine.App, name, schedule string, since time.Time) {
	t.Helper()
	if err := a.Changed(); err != nil {
		t.Fatal(err)
	}
	h := clock.Hook{Name: name, Trigger: occurrence.Trigger{Schedule: occurrence.Schedule(schedule)}, On: true, Keep: 14 * 24 * time.Hour}
	a.TickClock([]clock.Hook{h}, since)
}

func Daemon(t *testing.T, cfg string, plugins ...pluginapi.Plugin) (stop func()) {
	t.Helper()
	return RunDaemon(t, Load(t, cfg, plugins...))
}

func RunDaemon(t *testing.T, a *engine.App, serve ...engine.ServeMCP) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Daemon(ctx, serve...) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
	t.Cleanup(stop)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if s, err := a.Status(ctx, engine.StatusQuery{}); err == nil && s.ValidUntil != nil {
			return stop
		}
	}
	t.Fatal("the daemon never answered")
	return stop
}

func Notified(t *testing.T, a *engine.App, atLeast int) *notifications.File {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		f, err := a.Notifications()
		if err != nil {
			t.Fatal(err)
		}
		if len(f.Notifications) >= atLeast || time.Now().After(deadline) {
			return f
		}
	}
}

func SaveRun(t testing.TB, a *engine.App, e history.Entry) string {
	t.Helper()
	runs, err := history.Runs(a.Layout.History(), e.Hook, archive.Keep[history.Entry]{})
	if err == nil {
		e, err = runs.Append(e)
	}
	if err != nil {
		t.Fatal(err)
	}
	return e.ID
}
