package engine

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

const appRetry = 5 * time.Minute

type NeededApp struct {
	pluginapi.App
	Plugins []string
	Users   []string
	on      bool
}

func usesApp(x *Hook, app pluginapi.App) bool {
	if len(app.Tools) == 0 {
		return true
	}
	var tools []string
	if r := x.Prompt(); r != nil {
		tools = r.Tools
	}
	return slices.ContainsFunc(tools, func(t string) bool { return slices.Contains(app.Tools, t) })
}

func (a *App) NeededApps() ([]NeededApp, error) {
	all, err := a.runnables()
	if err != nil {
		return nil, err
	}
	byName := map[string]*NeededApp{}
	for _, x := range all {
		on := a.isOn(x)
		for _, s := range x.action.reaches(a) {
			for _, app := range a.Plugins.AppsOf(s) {
				if !usesApp(x, app) {
					continue
				}
				n := byName[app.Name]
				if n == nil {
					n = &NeededApp{App: app}
					byName[app.Name] = n
				}
				if !slices.Contains(n.Plugins, s) {
					n.Plugins = append(n.Plugins, s)
				}
				if !slices.Contains(n.Users, x.Name()) {
					n.Users = append(n.Users, x.Name())
				}
				n.on = n.on || on
			}
		}
	}
	out := make([]NeededApp, 0, len(byName))
	for _, n := range byName {
		sort.Strings(n.Plugins)
		sort.Strings(n.Users)
		out = append(out, *n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (a *App) isOn(x *Hook) bool {
	cfg, err := a.RunConfig(x)
	if err != nil || !cfg.Enabled {
		return false
	}
	why, _, err := a.TrustProblem(x)
	return err == nil && why == ""
}

type appKeeper struct {
	mu    sync.Mutex
	tried map[string]time.Time
}

func (k *appKeeper) keep(ctx context.Context, a *App, now time.Time) {
	vals, err := a.Settings()
	if err != nil || !vals.Bool("plugins.open-apps") {
		return
	}
	apps, err := a.NeededApps()
	if err != nil {
		logf("apps: %v", err)
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tried == nil {
		k.tried = map[string]time.Time{}
	}
	for _, n := range apps {
		if !n.on || a.Plugins.Apps.AppRunning(n.App) || now.Sub(k.tried[n.Name]) < appRetry {
			continue
		}
		k.tried[n.Name] = now
		if err := a.Plugins.Apps.OpenApp(ctx, n.App); err != nil {
			logf("apps: %v", err)
			continue
		}
		logf("apps: opened %s (%s use it)", n.Name, strings.Join(n.Users, ", "))
	}
}

func (a *App) appSteps() ([]SetupStep, error) {
	apps, err := a.NeededApps()
	if err != nil {
		return nil, err
	}
	steps := make([]SetupStep, 0, len(apps))
	for _, n := range apps {
		running := a.Plugins.Apps.AppRunning(n.App)
		who := strings.Join(n.Users, ", ")
		subject := n.Plugins[0]
		if first, _, ok := a.Plugins.FindApp(subject); !ok || first.Name != n.Name {
			subject = n.Name
		}
		st := SetupStep{Step: StepApp, Subject: subject, Title: "Keep " + n.Name + " running", Done: running,
			Status:   "Running; used by " + who,
			Ask:      "Open " + n.Name + "? " + who + " need it running.",
			Commands: []string{product.Command + " plugins open-app " + shellQuote(subject)}}
		if !running {
			st.Status = "Not running; used by " + who
		}
		steps = append(steps, st)
	}
	return steps, nil
}

func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
