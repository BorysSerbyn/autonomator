package engine

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

const appRetry = 5 * time.Minute

type NeededApp struct {
	Name  string
	By    []Source
	Users []string
	on    bool
}

func (a *App) NeededApps() ([]NeededApp, error) {
	all, err := a.runnables()
	if err != nil {
		return nil, err
	}
	byName := map[string]*NeededApp{}
	use := func(deps []appDependency, user string, on bool) {
		for _, d := range deps {
			if d.hold {
				continue
			}
			n := byName[d.app]
			if n == nil {
				n = &NeededApp{Name: d.app}
				byName[d.app] = n
			}
			if !slices.Contains(n.By, d.by) {
				n.By = append(n.By, d.by)
			}
			if !slices.Contains(n.Users, user) {
				n.Users = append(n.Users, user)
			}
			n.on = n.on || on
		}
	}
	heard := map[string]bool{}
	for _, x := range all {
		on := a.isOn(x)
		use(x.action.apps(a), x.Name(), on)
		if t := x.trigger.approval(); t != nil && on {
			heard[t.Stream] = true
		}
	}
	ws, _, err := a.Streams()
	if err != nil {
		return nil, err
	}
	for _, w := range ws {
		x := StreamInstallation(w)
		enabled, _ := a.Enabled(x)
		why, _, err := a.TrustProblem(x)
		use(dependenciesOf(w.Program, Source{SourceStream, w.Name}), w.Name, heard[w.Name] && enabled && err == nil && why == "")
	}
	out := make([]NeededApp, 0, len(byName))
	for _, n := range byName {
		sort.Strings(n.Users)
		sort.Slice(n.By, func(i, j int) bool { return n.By[i].Kind+n.By[i].Name < n.By[j].Kind+n.By[j].Name })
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

func init() {
	externalAppStore.inUse = func(a *App, name string) error {
		needed, err := a.NeededApps()
		if err != nil {
			return err
		}
		for _, n := range needed {
			if n.Name == name {
				return fmt.Errorf("%s is needed by %s: change them first", name, strings.Join(n.Users, ", "))
			}
		}
		return nil
	}
}

func useApps(ctx context.Context, a *App, x *Hook) error {
	deps := x.action.apps(a)
	for _, name := range appNames(deps, true) {
		if err := a.closeExternalApp(ctx, name); err != nil {
			return err
		}
	}
	for _, name := range appNames(deps, false) {
		if err := a.OpenExternalApp(ctx, name); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) openAppsOf(ctx context.Context, plugin string) error {
	p, ok := a.Plugins.Find(plugin)
	if !ok {
		return nil
	}
	for _, d := range p.Needs {
		if len(d.Tools) > 0 {
			continue
		}
		if err := a.OpenExternalApp(ctx, d.App); err != nil {
			return err
		}
	}
	return nil
}

type appKeeper struct {
	mu    sync.Mutex
	tried map[string]time.Time
}

func (k *appKeeper) keep(ctx context.Context, a *App, now time.Time) {
	vals, err := a.Settings()
	if err != nil || !vals.Bool("apps.keep-open") {
		return
	}
	needed, err := a.NeededApps()
	if err != nil {
		logf("apps: %v", err)
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tried == nil {
		k.tried = map[string]time.Time{}
	}
	for _, n := range needed {
		if !n.on || now.Sub(k.tried[n.Name]) < appRetry {
			continue
		}
		if d, err := a.FindExternalApp(n.Name); err != nil || a.Processes.Running(d.Process) || len(a.heldBy(n.Name)) > 0 {
			continue
		}
		k.tried[n.Name] = now
		if err := a.OpenExternalApp(ctx, n.Name); err != nil {
			logf("apps: %v", err)
			continue
		}
		logf("apps: opened %s (%s need it)", n.Name, strings.Join(n.Users, ", "))
	}
}

func (a *App) installBuiltinApps(ctx context.Context) {
	needed, err := a.NeededApps()
	if err != nil {
		logf("apps: %v", err)
		return
	}
	list, err := shipped()
	if err != nil {
		logf("apps: %v", err)
		return
	}
	for _, n := range needed {
		if externalAppStore.Exists(a.Layout, n.Name) || !slices.ContainsFunc(n.By, a.builtinPlugin) {
			continue
		}
		i := slices.IndexFunc(list, func(t templates.Template) bool { return t.Kind == templates.KindApp && t.Name == n.Name })
		if i < 0 {
			continue
		}
		if _, _, err := a.InstallTemplate(ctx, TemplatePlan{Name: n.Name, Template: list[i]}, nil, io.Discard); err != nil {
			logf("apps: installing %s, which %s need: %v", n.Name, strings.Join(n.Users, ", "), err)
			continue
		}
		if err := a.trustNow(n.Name); err != nil {
			logf("apps: trusting %s: %v", n.Name, err)
			continue
		}
		logf("apps: installed %s from %s, which %s need", n.Name, list[i].ID, strings.Join(n.Users, ", "))
	}
}

func (a *App) builtinPlugin(s Source) bool {
	return s.Kind == SourcePlugin && slices.ContainsFunc(a.builtin, func(p pluginapi.Plugin) bool { return p.Name == s.Name })
}
