package engine

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// Apps plugins need running (pluginapi.Plugin.App): setup's step while one
// isn't, opening one before connecting to its plugin, and the scheduler
// keeping them open (plugins.open-apps).

// appRetry is how soon the scheduler tries again to open an app that it
// opened and that still isn't running (one that quits at once, say).
const appRetry = 5 * time.Minute

// NeededApp is an app plugins need running, and who uses it.
type NeededApp struct {
	pluginapi.App
	// Plugins are the plugins that need it, sorted.
	Plugins []string
	// Users are the routines and hooks that use those plugins, sorted.
	Users []string
	// on are the users that are on (enabled and trusted): the scheduler
	// keeps the app open for them.
	on bool
}

// allowedTools are the tools x allows (an LLM routine's, or a hook's
// prompt's); a program allows none.
func allowedTools(x Runnable) []string {
	switch v := x.(type) {
	case *llmRoutine:
		return v.r.Tools
	case *hook:
		return allowedTools(v.action)
	}
	return nil
}

// usesApp is whether x needs app: always, unless the app is only for some
// tools and x allows none of them.
func usesApp(x Runnable, app pluginapi.App) bool {
	if len(app.Tools) == 0 {
		return true
	}
	return slices.ContainsFunc(allowedTools(x), func(t string) bool { return slices.Contains(app.Tools, t) })
}

// NeededApps are the apps the routines and hooks use (through their plugins,
// and those plugins' plugins), by name.
func (a *App) NeededApps() ([]NeededApp, error) {
	all, _, err := a.All()
	if err != nil {
		return nil, err
	}
	hooks, _, err := a.Hooks()
	if err != nil {
		return nil, err
	}
	byName := map[string]*NeededApp{}
	for _, x := range append(all, hooks...) {
		on := a.isOn(x)
		for _, s := range x.reaches(a) {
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

// isOn reports whether x runs by itself: enabled and trusted.
func (a *App) isOn(x Runnable) bool {
	cfg, err := x.runConfig(a)
	if err != nil || !cfg.Enabled {
		return false
	}
	why, _, err := a.TrustProblem(x)
	return err == nil && why == ""
}

// appKeeper is the scheduler's: it opens the apps that routines and hooks
// that are on need, trying an app it opened that still isn't running again
// only after appRetry.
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
		if !n.on || plugins.AppRunning(n.App) || now.Sub(k.tried[n.Name]) < appRetry {
			continue
		}
		k.tried[n.Name] = now
		if err := plugins.OpenApp(ctx, n.App); err != nil {
			logf("apps: %v", err)
			continue
		}
		logf("apps: opened %s (%s use it)", n.Name, strings.Join(n.Users, ", "))
	}
}

// appSteps is a step per app the routines and hooks need: done while it's
// running.
func (a *App) appSteps() ([]SetupStep, error) {
	apps, err := a.NeededApps()
	if err != nil {
		return nil, err
	}
	steps := make([]SetupStep, 0, len(apps))
	for _, n := range apps {
		running := plugins.AppRunning(n.App)
		who := strings.Join(n.Users, ", ")
		// What `plugins open-app` takes: the plugin, for its first app;
		// another app by its name.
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

// shellQuote is s as one shell word (an app's name may have spaces).
func shellQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
