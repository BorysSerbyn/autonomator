package engine

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/scheduler"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// The package's own tests can't use enginetest (it imports the engine).

// load is Load with apps never found nor opened: tests never look for or
// open a real app (useFakeApps gives a test its own).
func load(path string, list []pluginapi.Plugin, store secrets.Store) (*App, error) {
	a, err := Load(path, list, store)
	if err == nil {
		a.Plugins.Apps = plugins.Apps{Running: func(string) bool { return false }, Open: func(string) error { return errors.New("tests don't open apps") }}
	}
	return a, err
}

// testApp is an app on an empty data folder.
func testApp(t testing.TB) *App {
	t.Helper()
	a, err := load(filepath.Join(t.TempDir(), "config.yaml"), nil, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// waitOutcome waits until a routine's last run in run status has the outcome.
func waitOutcome(t *testing.T, a *App, name string, want runstatus.Outcome) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		s, _ := runstatus.Load(a.Layout.RunStatus())
		for _, r := range s.Routines {
			if r.Name == name && r.LastRun != nil && r.LastRun.Outcome == want {
				return
			}
		}
	}
	t.Fatalf("%s never became %s", name, want)
}

func record(a *App, name string, occ occurrence.Occurrence, run runstatus.Run) {
	recordRun(a, nil, name, occ, run, nil)
}

func daemonPass(t testing.TB, a *App) *pass {
	t.Helper()
	p, err := a.plan(nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func jobsOf(t testing.TB, a *App) []scheduler.Job { return daemonPass(t, a).jobs }

func syncWatchers(ctx context.Context, e *events, a *App) {
	p, err := a.plan(nil, time.Now())
	if err == nil {
		e.sync(ctx, a, p.listening)
	}
}

func statusFile(t testing.TB, a *App, now time.Time) *runstatus.Status {
	t.Helper()
	if err := a.InitTrust(); err != nil {
		t.Fatal(err)
	}
	if err := a.SyncStatus(now); err != nil {
		t.Fatal(err)
	}
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func statusOf(t testing.TB, a *App, now time.Time) map[string]runstatus.Routine {
	t.Helper()
	s := statusFile(t, a, now)
	out := map[string]runstatus.Routine{}
	for _, r := range append(s.Routines, s.Hooks...) {
		out[r.Name] = r
	}
	return out
}

func statusProblems(t testing.TB, a *App) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range statusFile(t, a, time.Now()).Routines {
		if r.Problem != "" {
			out[r.Name] = r.Problem
		}
	}
	return out
}
