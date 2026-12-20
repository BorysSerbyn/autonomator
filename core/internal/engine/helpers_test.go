package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func testApp(t testing.TB) *App {
	t.Helper()
	a, err := Load(filepath.Join(t.TempDir(), "config.yaml"), nil, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	ownState(a)
	return a
}

func ownState(a *App) {
	a.OwnState()
	a.graph.loop.onEachChange(nil, nil, (&daemon{live: a.graph}).act)
}

func restarted(a *App) {
	owned.Delete(a.Layout.Data())
	a.graph = nil
	ownState(a)
}

func sensedNow(a *App, read sense) error {
	ms, err := read(context.Background(), a, dispatch.Due{})
	return errors.Join(err, a.graph.loop.apply(ms...))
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

func readGapsAt(t testing.TB, a *App, now time.Time) {
	t.Helper()
	loaded(a)
	for _, n := range installed[*automation](a.graph) {
		if err := a.gapsFromHistory(n, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.graph.save(); err != nil {
		t.Fatal(err)
	}
}

func readRunsNow(t testing.TB, a *App) {
	t.Helper()
	readGapsAt(t, a, time.Now())
}

func lastRunOf(a *App, name string) *runstatus.Run {
	f, _ := a.RunFacts()
	return f.Ran(name).LastRun
}

func waitOutcome(t *testing.T, a *App, name string, want runstatus.Outcome) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		for _, r := range judgedStatus(t, a, time.Now()).Entries {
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
		out = append(out, job{Name: h.Name, Schedule: string(h.Trigger.Schedule), Enabled: h.On, Parallel: h.Parallel})
	}
	return out
}

func judgedStatus(t testing.TB, a *App, now time.Time) *runstatus.Status {
	t.Helper()
	return judgedOn(t, a, a.graph, now)
}

func judgedOn(t testing.TB, a *App, g *graph, now time.Time) *runstatus.Status {
	t.Helper()
	if g.app == nil {
		on, err := Load(a.Layout.Config(), a.builtin, a.Plugins.Secrets)
		if err != nil {
			t.Fatal(err)
		}
		on.graph, g.app = g, on
	}
	_ = g.reload()
	s, err := g.status(now, StatusQuery{})
	if err != nil {
		t.Fatal(err)
	}
	return next(nil, s, now, now.Add(HeartbeatTTL))
}

func statusOf(t testing.TB, a *App, now time.Time) map[string]runstatus.Entry {
	t.Helper()
	s := judgedStatus(t, a, now)
	out := map[string]runstatus.Entry{}
	for _, r := range s.Entries {
		out[r.Name] = r
	}
	return out
}

func statusProblems(t testing.TB, a *App) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range judgedStatus(t, a, time.Now()).Entries {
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

func writePrompt(t testing.TB, a *App, name, front string) *Automation {
	t.Helper()
	x := writeUntrusted(t, a, name, front)
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	return x
}

func writeUntrusted(t testing.TB, a *App, name, front string) *Automation {
	t.Helper()
	src := "---\n" + front + "---\nGo."
	if front == "" {
		src = "Go.\n"
	}
	writeFile(t, promptPath(a.Layout, name, src), src)
	told(t, a)
	x, err := a.Runnable(name)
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

func storeAdd(a *App, name, path string, replace bool) (hooks.Definition, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return hooks.Definition{}, err
	}
	defer a.Reread()
	return store.Automations{Dir: a.Layout.Automations()}.Write(name, path, raw, replace)
}

func promptPath(l Layout, name, _ string) string {
	return filepath.Join(store.Automations{Dir: l.Automations()}.Prompts(), name+".prompt")
}

func reloaded(t *testing.T, a *App) *App {
	t.Helper()
	cur, err := Load(a.Layout.Config(), nil, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	cur.OwnState()
	return cur
}

func loaded(a *App) *graph {
	_ = a.graph.reload()
	return a.graph
}

func told(t testing.TB, a *App) {
	t.Helper()
	if err := a.Changed(); err != nil {
		t.Fatal(err)
	}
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
	b, err := Load(a.Layout.Config(), a.builtin, a.Plugins.Secrets)
	if err != nil {
		t.Fatal(err)
	}
	b.OwnState()
	loaded(b)
	return b
}
