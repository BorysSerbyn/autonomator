package engine

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
