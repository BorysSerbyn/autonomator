package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func testApp(t testing.TB) *App {
	t.Helper()
	a, err := Load(filepath.Join(t.TempDir(), "config.yaml"), secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	return withGraph(a)
}

func withGraph(a *App) *App {
	g := a.loadSaved()
	_ = g.reload()
	g.loop.onEachChange(g.holdingAfter, func(context.Context) error { return nil }, (&daemon{live: g}).act)
	_ = g.loop.apply(&everythingLoaded{})
	return a
}

func (g *graph) holdingAfter(changed []string, _ bool) func(context.Context) error {
	for _, key := range changed {
		if g.savedKeys()[key] {
			_ = g.saveState(key)
		}
		if name, ok := strings.CutPrefix(key, automationKey); ok && g.automation(name) != nil {
			_ = makePing(g.automation(name))(context.Background(), g.app, dispatch.Due{})
		}
	}
	if slices.Contains(changed, g.dataFolder().Key()) {
		_ = deleteGoneStateFiles(context.Background(), g.app, dispatch.Due{})
	}
	return nil
}

func servesNothing(context.Context) (wait func(), err error) { return func() {}, nil }

func restarted(a *App) {
	withGraph(a)
}

func sensedNow(a *App, read mutating) error {
	ms, err := read(context.Background(), a, dispatch.Due{})
	return errors.Join(err, a.graph.loop.apply(ms...))
}

func pipelineOf(t testing.TB, a *App) *pipeline {
	ctx, cancel := context.WithCancel(context.Background())
	p := newPipeline(ctx, a)
	t.Cleanup(func() {
		cancel()
		p.stop()
	})
	return p
}

func ranByHand(g *graph, h *Hook) error {
	return g.runOwn(context.Background(), h, dispatch.Due{Occurrence: occurrence.At(h.Name, occurrence.Manual, time.Now())})
}

func ranNamed(a *App, name string) error {
	h, err := a.graph.hookNamed(name)
	if err != nil {
		return err
	}
	return ranByHand(a.graph, h)
}

func ok[T any](v T, err error) func(testing.TB) T {
	return func(t testing.TB) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func recordRan(t testing.TB, a *App, name string, run runstatus.Run) {
	t.Helper()
	if err := a.change(&ranRun{Name: name, Entry: history.Entry{Run: run}}); err != nil {
		t.Fatal(err)
	}
}

func started(a *App, stream string) streams.Log {
	_ = a.graph.loop.apply(&streamReading{Name: stream, Read: streams.Read{At: time.Now(), Started: true}})
	return a.graph.streamLog(stream)
}

func lastRunOf(a *App, name string) *runstatus.Run {
	f, _ := a.RunFacts()
	return f.Ran(name).LastRun
}

func waitOutcome(t *testing.T, a *App, name string, want runstatus.Outcome) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		for _, r := range judgedStatus(t, a, time.Now()).Rows {
			if r.Name == name && r.LastRun != nil && r.LastRun.Outcome == want {
				return
			}
		}
	}
	t.Fatalf("%s never became %s", name, want)
}

func daemonPass(t testing.TB, a *App) *pass {
	t.Helper()
	return loaded(a).plan(time.Now())
}

type job struct {
	Name                           string
	Schedule                       string
	Enabled, Parallel, StandsAlone bool
}

func jobsOf(t testing.TB, a *App) []job {
	p := daemonPass(t, a)
	var out []job
	for _, h := range p.clocked {
		if h.Blocked {
			continue
		}
		out = append(out, job{Name: h.Name, Schedule: string(h.Trigger.Schedule), Enabled: h.On, Parallel: h.Parallel})
	}
	return out
}

func judgedStatus(t testing.TB, a *App, now time.Time) *runstatus.Snapshot {
	t.Helper()
	return judgedOn(t, a, a.graph, now)
}

func judgedOn(t testing.TB, a *App, g *graph, now time.Time) *runstatus.Snapshot {
	t.Helper()
	if g.app == nil {
		on, err := Load(a.Layout.Config(), a.Plugins.Secrets)
		if err != nil {
			t.Fatal(err)
		}
		on.hold(g)
	}
	_ = g.reload()
	s, err := g.snapshot(now, StatusQuery{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func statusOf(t testing.TB, a *App, now time.Time) map[string]runstatus.Entry {
	t.Helper()
	s := judgedStatus(t, a, now)
	out := map[string]runstatus.Entry{}
	for _, r := range s.Rows {
		out[r.Name] = r
	}
	return out
}

func statusProblems(t testing.TB, a *App) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range judgedStatus(t, a, time.Now()).Rows {
		var own []string
		for _, p := range r.Problems {
			if p.Health == runstatus.HealthError {
				own = append(own, p.Text+" "+p.Fix)
			}
		}
		if len(own) > 0 {
			out[r.Name] = strings.Join(own, "; ")
		}
	}
	return out
}

func writePrompt(t testing.TB, a *App, name, front string) *automationDefinition {
	t.Helper()
	x := writeUntrusted(t, a, name, front)
	if err := a.TrustNow(x.Name()); err != nil {
		t.Fatal(err)
	}
	return x
}

func writeUntrusted(t testing.TB, a *App, name, front string) *automationDefinition {
	t.Helper()
	src := "---\n" + front + "---\nGo."
	if front == "" {
		src = "Go.\n"
	}
	writeFile(t, promptPath(a.Layout, name, src), src)
	told(t, a)
	x, err := a.InstalledAutomation(name)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func writeFile(t testing.TB, path, src string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}

func storeAdd(a *App, name, path string) (automations.Definition, error) {
	defer func() { _ = a.graph.reload() }()
	dir := a.Layout.Automations()
	if err := written(dir, name, path, automations.Parse, automations.Stage, automations.Write); err != nil {
		return automations.Definition{}, err
	}
	return automations.ReadIn(dir, name)
}

func writeStream(a *App, name, path string) error {
	return written(a.Layout.Streams(), name, path, streams.Parse, streams.Stage, streams.Write)
}

func written[D any](dir, name, path string, parse func(name, path, source string) (D, error), stage func(dir string, d D) (string, error), write func(dir string, d D, staged string) error) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	d, err := parse(name, path, string(raw))
	if err != nil {
		return err
	}
	staged, err := stage(dir, d)
	if err != nil {
		return err
	}
	return write(dir, d, staged)
}

func promptPath(l Layout, name, _ string) string {
	return automations.PromptPath(l.Automations(), name)
}

func reloaded(t *testing.T, a *App) *App {
	t.Helper()
	cur, err := Load(a.Layout.Config(), secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	return withGraph(cur)
}

func loaded(a *App) *graph {
	_ = a.graph.reload()
	return a.graph
}

func told(t testing.TB, a *App) {
	t.Helper()
	_ = a.graph.reload()
	if err := a.graph.loop.changed(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func setEnabled(t *testing.T, a *App, hook string, on bool) time.Time {
	t.Helper()
	if _, err := a.SetEnabled(Hooks, hook, on); err != nil {
		t.Fatal(err)
	}
	return time.Now()
}

func problemSaying(ps []runstatus.Reason, text string) *runstatus.Reason {
	for i := range ps {
		if strings.Contains(ps[i].Text, text) {
			return &ps[i]
		}
	}
	return nil
}

func (a *App) reloaded(t *testing.T) *App {
	t.Helper()
	b, err := Load(a.Layout.Config(), a.Plugins.Secrets)
	if err != nil {
		t.Fatal(err)
	}
	return withGraph(b)
}

func published(s *runstatus.Status, key string) runstatus.Node {
	if i := slices.IndexFunc(s.Nodes, func(n runstatus.Node) bool { return n.Key == key }); i >= 0 {
		return s.Nodes[i]
	}
	return runstatus.Node{}
}

func waiting(s *runstatus.Snapshot) int {
	n := 0
	for _, r := range s.Reaching() {
		if strings.Contains(r.Text, "to acknowledge") {
			n++
		}
	}
	return n
}
