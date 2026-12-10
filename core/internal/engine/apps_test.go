//go:build unix

package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type fakeApps struct {
	mu      sync.Mutex
	running map[string]bool
	opened  []string
	broken  bool
}

func useFakeApps(a *App) *fakeApps {
	f := &fakeApps{running: map[string]bool{}}
	a.Plugins.Apps = plugins.Apps{StartWait: 10 * time.Millisecond, Running: func(p string) bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.running[p]
	}, Open: func(path string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.opened = append(f.opened, path)
		if !f.broken {
			f.running[strings.TrimSuffix(filepath.Base(path), ".app")] = true
		}
		return nil
	}}
	return f
}

func (f *fakeApps) openedApps() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.opened)
}

func bridgeApp(t *testing.T) (*App, pluginapi.App) {
	t.Helper()
	app := pluginapi.App{Name: "Bridge", Path: filepath.Join(t.TempDir(), "Bridge.app"), Process: "Bridge"}
	if err := os.MkdirAll(app.Path, 0o700); err != nil {
		t.Fatal(err)
	}
	bridge := pluginapi.Plugin{Name: "bridge", App: &app, InProcess: &pluginapi.InProcess{
		Serve: func(pluginapi.Host) (*sdk.Server, error) {
			return sdk.NewServer(&sdk.Implementation{Name: "bridge"}, nil), nil
		},
	}}
	calendar := pluginapi.Plugin{Name: "calendar", InProcess: &pluginapi.InProcess{
		Serve: func(pluginapi.Host) (*sdk.Server, error) {
			return sdk.NewServer(&sdk.Implementation{Name: "calendar"}, nil), nil
		},
		Uses: func(pluginapi.Host) []string { return []string{"bridge"} },
	}}
	return permApp(t, "", bridge, calendar), app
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
	a, app := bridgeApp(t)
	apps := useFakeApps(a)
	if st := appStep(t, a); st != nil {
		t.Fatalf("a step with nothing using it: %+v", st)
	}
	x := writePrompt(t, a, "standup", "autonomator.servers: [calendar]\n")
	if st := appStep(t, a); st == nil || st.Done || st.Title != "Keep Bridge running" || st.Subject != "bridge" ||
		st.Status != "Not running; used by standup" || !strings.Contains(st.Commands[0], "plugins open-app bridge") || len(apps.openedApps()) != 0 {
		t.Fatalf("setup: %+v, opened %v", st, apps.openedApps())
	}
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
	if len(apps.openedApps()) != 0 {
		t.Fatalf("opened for a routine that's off: %v", apps.openedApps())
	}
	set("routines.standup.enabled", "true")
	a = a.reloaded(t)
	x, _ = a.Find("standup")
	if err := a.Trust(x); err != nil {
		t.Fatal(err)
	}
	apps.broken = true
	k.keep(context.Background(), a, now)
	k.keep(context.Background(), a, now.Add(time.Minute))
	if !slices.Equal(apps.openedApps(), []string{app.Path}) {
		t.Fatalf("opened %v, or tried again at once", apps.openedApps())
	}
	k.keep(context.Background(), a, now.Add(appRetry))
	if len(apps.openedApps()) != 2 {
		t.Fatalf("didn't try again: %v", apps.openedApps())
	}
	set("plugins.open-apps", "false")
	k.keep(context.Background(), a.reloaded(t), now.Add(3*appRetry))
	if len(apps.openedApps()) != 2 {
		t.Fatalf("opened with plugins.open-apps off: %v", apps.openedApps())
	}
}
