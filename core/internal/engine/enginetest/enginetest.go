package enginetest

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/archive"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/wire"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/todo"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/update"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	approvals "github.com/BorysSerbyn/autonomator/core/internal/trust"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

var Secrets secrets.Store = secrets.NewMemory()

var AssetName = update.AssetName

func init() { wire.Connect() }

func Load(t testing.TB, cfg string) *engine.CommandsOwn {
	t.Helper()
	return engine.NewCommandsOwn(engine.LayoutOf(cfg), Secrets)
}

func Set(t *testing.T, cfg, key, value string) {
	t.Helper()
	if err := (settings.Store{Path: cfg}).Set(key, value); err != nil {
		t.Fatal(err)
	}
	FilesChanged(t, Load(t, cfg))
}

type Backend struct {
	As        string
	Costs     []float64
	Gates     map[string]chan struct{}
	Jobs      chan<- llm.Job
	SessionID string
	KilledErr error
}

func (b *Backend) Name() string { return cmp.Or(b.As, "fake") }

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
	if len(b.Costs) > 0 {
		out.CostUSD, b.Costs = b.Costs[0], b.Costs[1:]
	}
	if j.SaveSession {
		out.SessionID = j.SessionID
		if b.SessionID != "" {
			out.SessionID = b.SessionID
		}
	}
	return out, nil
}

func UseBackend(t *testing.T, r llm.Runner) {
	t.Cleanup(registry.ReplaceForTests(claudecode.Name, func(e llm.Env) llm.Backend {
		return &testBackend{Backend: claudecode.New(e), runner: r}
	}))
}

func UseAPI(t *testing.T, r llm.Runner) {
	t.Cleanup(registry.ReplaceAPIsForTests(func(name string, to api.Connection, e llm.Env) llm.Backend {
		return &testBackend{Backend: api.New(name, to, e), runner: r}
	}))
}

func AddProvider(t *testing.T, cfg, name string, fields map[string]string) {
	t.Helper()
	a := Load(t, cfg)
	if err := providers.Write(a.Layout.Providers(), name, fields); err != nil {
		t.Fatal(err)
	}
	FilesChanged(t, a)
}

func onClaudeCode(source string) string {
	if head, rest, is := strings.Cut(source, "---\n"); is && head == "" && !strings.Contains(rest, settings.LLMProvidersField) {
		return "---\nautonomator.llmProviders: [" + claudecode.Name + "]\n" + rest
	}
	return source
}

func UsePlanUsage(t *testing.T, limits ...usage.Limit) {
	planUsage = func() ([]usage.Limit, error) { return limits, nil }
	t.Cleanup(func() { planUsage = noPlan })
}

func noPlan() ([]usage.Limit, error) { return nil, usage.Unreadable("no Claude plan in tests") }

var planUsage = noPlan

type testBackend struct {
	llm.Backend
	runner llm.Runner
}

func (b *testBackend) New() (llm.Runner, error)                       { return b.runner, nil }
func (*testBackend) Ready() (said.Text, string)                       { return said.Text{}, "" }
func (*testBackend) PlanUsage(context.Context) ([]usage.Limit, error) { return planUsage() }

func Fixture(t *testing.T, hooksByConcurrency map[string]string, gates map[string]chan struct{}) *engine.CommandsOwn {
	t.Helper()
	return FixtureAt(t, filepath.Join(t.TempDir(), "config.yaml"), hooksByConcurrency, gates)
}

func FixtureAt(t *testing.T, cfg string, hooksByConcurrency map[string]string, gates map[string]chan struct{}) *engine.CommandsOwn {
	t.Helper()
	AddProvider(t, cfg, claudecode.Name, nil)
	dir := engine.LayoutOf(cfg).Automations()
	for name, conc := range hooksByConcurrency {
		WritePrompt(t, dir, name, "---\nautonomator.outcome: {done: It went., nothingToDo: []}\nautonomator.concurrency: "+conc+"\n---\nGo. {{> memories}}\n")
	}
	UseBackend(t, &Backend{Gates: gates})
	a := Load(t, cfg)
	if len(hooksByConcurrency) > 0 {
		defer Daemon(t, cfg)()
	}
	for name := range hooksByConcurrency {
		trust(t, a, engine.Hooks, name)
	}
	return a
}

func LastRun(a *engine.CommandsOwn, name string) *runstatus.Run {
	h, err := a.HookView(name)
	if err != nil {
		return nil
	}
	return h.LastRun
}

func SaveNotification(t testing.TB, a *engine.CommandsOwn, n notifications.Notification, at time.Time) notifications.Notification {
	t.Helper()
	savedWhileStopped(t, a, func() error {
		told, err := archive.Open(a.Layout.Notices(), archive.Keep[notifications.Notification]{})
		if err == nil {
			n, err = told.Append(notifications.New(n, at))
		}
		if err == nil && n.Acknowledge {
			err = waitsOn(a.Layout.StateOf("automation:"+n.Hook), n.ID)
		}
		return err
	})
	return n
}

func waitsOn(path, id string) error {
	return keep(path, "waiting", func(waiting []string) []string { return append(waiting, id) })
}

func SaveSettings(t testing.TB, a *engine.CommandsOwn, name string, chosen map[string]string) {
	t.Helper()
	savedWhileStopped(t, a, func() error {
		return keep(a.Layout.StateOf("automation:"+name), "settings", func(map[string]string) map[string]string { return chosen })
	})
}

func keep[T any](path, field string, now func(was T) T) error {
	entry, err := atomicfile.ReadStates(path)
	if err != nil {
		return err
	}
	was, err := atomicfile.Load[T](entry, field)
	if err != nil {
		return err
	}
	if entry[field], err = json.Marshal(now(was)); err != nil {
		return err
	}
	return atomicfile.WriteJSON(path, entry)
}

func SaveGap(t testing.TB, a *engine.CommandsOwn, name string, at time.Time) {
	t.Helper()
	savedWhileStopped(t, a, func() error {
		items, err := todo.Open(a.Layout.ToDo(name))
		if err != nil {
			return err
		}
		return items.Add(todo.Missed(at, time.Now(), occurrence.StoredClock))
	})
}

func SaveRun(t testing.TB, a *engine.CommandsOwn, e history.Entry) string {
	t.Helper()
	savedWhileStopped(t, a, func() error {
		runs, err := history.Runs(a.Layout.History(), e.Hook, archive.Keep[history.Entry]{})
		if err == nil {
			e, err = runs.Append(e)
		}
		return err
	})
	return e.ID
}

func StopDaemon(cfg string) {
	if r, ok := running.Load(cfg); ok {
		r.(*daemonRun).stop()
	}
}

func Follow(t testing.TB, cfg string, f engine.Followed, notes ...notifications.Standing) {
	t.Helper()
	r, ok := running.Load(cfg)
	if !ok {
		t.Fatal("no daemon follows its remotes")
	}
	if err := r.(*daemonRun).app.ChangeFollowed(f, notes...); err != nil {
		t.Fatal(err)
	}
}

func savedWhileStopped(t testing.TB, a *engine.CommandsOwn, save func() error) {
	t.Helper()
	cfg := a.Layout.Config()
	was, ran := running.Load(cfg)
	StopDaemon(cfg)
	if err := save(); err != nil {
		t.Fatal(err)
	}
	if ran {
		RunDaemon(t, cfg, was.(*daemonRun).serve)
	}
}

func WaitOutcome(t *testing.T, a *engine.CommandsOwn, name string, want runstatus.Outcome) {
	t.Helper()
	WaitRun(t, a, name, string(want), func(run runstatus.Run) bool { return run.Outcome == want })
}

func WaitRun(t *testing.T, a *engine.CommandsOwn, name, what string, done func(runstatus.Run) bool) {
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
	if err := os.WriteFile(path, []byte(onClaudeCode(src)), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func AddProgram(t *testing.T, a *engine.CommandsOwn, name, desc, body string, trusted bool) programs.Program {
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

func RunByDaemon(a *engine.CommandsOwn, name string) chan error {
	done := make(chan error, 1)
	go func() {
		_, err := a.RunByDaemon(context.Background(), engine.RunAsked{Name: name}, io.Discard)
		done <- err
	}()
	return done
}

func AddStream(t *testing.T, a *engine.CommandsOwn, name, desc, body string, trusted bool) streams.Definition {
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
	FilesChanged(t, a)
	if trusted {
		trust(t, a, engine.Streams, name)
	}
	return w
}

func AddHook(t *testing.T, a *engine.CommandsOwn, name, file, source, body string, trusted bool) automations.Definition {
	t.Helper()
	src := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(src, "act"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(src, file)
	if err := os.WriteFile(path, []byte(onClaudeCode(source)), 0o600); err != nil {
		t.Fatal(err)
	}
	return addFrom(t, a, name, path, trusted)
}

func addFrom(t *testing.T, a *engine.CommandsOwn, name, path string, trusted bool) automations.Definition {
	t.Helper()
	written(t, a.Layout.Automations(), name, path, automations.Parse, automations.Stage, automations.Write)
	FilesChanged(t, a)
	if trusted {
		trust(t, a, engine.Hooks, name)
	}
	h, err := automations.ReadIn(a.Layout.Automations(), name)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func trust(t *testing.T, a *engine.CommandsOwn, s engine.Store, name string) {
	t.Helper()
	r, err := a.ReviewTrust(s, name)
	if err == nil {
		maps.DeleteFunc(r.Approvals, func(key string, _ approvals.Approval) bool { return !strings.HasSuffix(key, ":"+name) })
		on := engine.OnlyTrust
		if s == engine.Hooks {
			on = engine.OnlyIt
		}
		_, err = a.ApplyTrust(s, name, r, on)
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

func UpdateHook(t *testing.T, a *engine.CommandsOwn, name, file, source, body string) {
	t.Helper()
	src := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(src, "act"), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(src, file)
	if err := os.WriteFile(path, []byte(onClaudeCode(source)), 0o600); err != nil {
		t.Fatal(err)
	}
	written(t, a.Layout.Automations(), name, path, automations.Parse, automations.Stage, automations.Write)
	FilesChanged(t, a)
}

func UpdateStream(t *testing.T, a *engine.CommandsOwn, name, desc, body string) {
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
	FilesChanged(t, a)
}

func FilesChanged(t testing.TB, a *engine.CommandsOwn) {
	t.Helper()
	if _, err := a.Status(context.Background(), engine.StatusQuery{Check: true}); err != nil {
		t.Fatal(err)
	}
}

func Daemon(t testing.TB, cfg string) (stop func()) {
	t.Helper()
	return RunDaemon(t, cfg, nil)
}

type daemonRun struct {
	app   *engine.App
	stop  func()
	serve engine.ServeMCP
}

var running sync.Map

func ServedMCP(ctx context.Context, servesAt func(url string)) error {
	servesAt("http://127.0.0.1:1/mcp")
	<-ctx.Done()
	return nil
}

func RunDaemon(t testing.TB, cfg string, serve engine.ServeMCP) (stop func()) {
	t.Helper()
	StopDaemon(cfg)
	a, asking := engine.NewApp(engine.LayoutOf(cfg), Secrets), Load(t, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	graphed := make(chan struct{})
	loaded := sync.OnceFunc(func() { close(graphed) })
	go func() {
		done <- a.Daemon(ctx, func(ctx context.Context, servesAt func(url string)) error {
			loaded()
			if serve == nil {
				return ServedMCP(ctx, servesAt)
			}
			return serve(ctx, servesAt)
		})
	}()
	run := &daemonRun{app: a, serve: serve}
	var once sync.Once
	run.stop = func() {
		once.Do(func() {
			running.CompareAndDelete(cfg, run)
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
	running.Store(cfg, run)
	t.Cleanup(run.stop)
	select {
	case <-graphed:
	case <-time.After(10 * time.Second):
		t.Fatal("the daemon never started")
	}
	stop = func() { StopDaemon(cfg) }
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if s, err := asking.Status(ctx, engine.StatusQuery{}); err == nil && s.ValidUntil != nil && s.Nodes[0].Says.String() != "Not checked yet" {
			return stop
		}
	}
	t.Fatal("the daemon never answered")
	return stop
}

func Notified(t *testing.T, a *engine.CommandsOwn, atLeast int) *notifications.File {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		f, err := a.Notifications(notifications.Which{Whose: runstatus.Whose{Own: true}})
		if err != nil {
			t.Fatal(err)
		}
		if len(f.Notifications) >= atLeast || time.Now().After(deadline) {
			return f
		}
	}
}
