package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/templates"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

const appRetry = 5 * time.Minute

type neededApp struct {
	Name  string
	Users []string
	on    bool
}

func (a *App) neededApps() ([]neededApp, error) {
	all, err := a.runnables()
	if err != nil {
		return nil, err
	}
	byName := map[string]*neededApp{}
	use := func(deps []appDependency, user string, on bool) {
		for _, d := range deps {
			if d.hold {
				continue
			}
			n := byName[d.app]
			if n == nil {
				n = &neededApp{Name: d.app}
				byName[d.app] = n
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
		use(dependenciesOf(w.Program, DependentView{programs.KindStream, w.Name}), w.Name, heard[w.Name] && enabled && err == nil && why == "")
	}
	out := make([]neededApp, 0, len(byName))
	for _, n := range byName {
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

func (a *App) dependents(keep func(appDependency) bool) (map[string][]string, error) {
	all, err := a.runnables()
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, x := range all {
		for _, d := range x.action.apps(a) {
			if keep(d) && !slices.Contains(out[d.app], x.Name()) {
				out[d.app] = append(out[d.app], x.Name())
			}
		}
	}
	return out, nil
}

func init() {
	externalAppStore.inUse = func(a *App, name string) error {
		needed, err := a.neededApps()
		if err != nil {
			return err
		}
		for _, n := range needed {
			if n.Name == name {
				return fmt.Errorf("%s is needed by %s: change them first", name, strings.Join(n.Users, ", "))
			}
		}
		holders, err := a.dependents(func(d appDependency) bool { return d.hold })
		if by := holders[name]; len(by) > 0 {
			return fmt.Errorf("%s is held closed by %s: change them first", name, strings.Join(by, ", "))
		}
		return err
	}
}

func prepareApps(ctx context.Context, a *App, x *Hook, dryRun bool) error {
	needed, held, err := x.appsOf(a)
	if err != nil {
		return err
	}
	if dryRun {
		held = nil
	}
	for _, name := range held {
		if err := a.closeExternalApp(ctx, name); err != nil {
			return err
		}
	}
	for _, name := range needed {
		if err := a.openApp(ctx, name); err != nil {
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
	needed, err := a.neededApps()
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
		if d, err := a.FindExternalApp(n.Name); err != nil || a.Processes.Running(d.Process) {
			continue
		}
		h := apps.HoldsOf(a.Layout.Locks(), n.Name)
		unguard, err := h.Guard(false)
		if errors.Is(err, filelock.ErrHeld) {
			continue
		}
		k.tried[n.Name] = now
		if err == nil {
			err = a.openUnlessHeld(ctx, h, n.Name, unguard)
		}
		if errors.Is(err, errHeldClosed) {
			delete(k.tried, n.Name)
			continue
		}
		if err != nil {
			logf("apps: %v", err)
			continue
		}
		logf("apps: opened %s (%s need it)", n.Name, strings.Join(n.Users, ", "))
	}
}

func (a *App) installBuiltinApps(ctx context.Context) {
	users, err := a.dependents(func(d appDependency) bool { return a.builtinPlugin(d.by) })
	if err != nil {
		logf("apps: %v", err)
		return
	}
	list, err := shipped()
	if err != nil {
		logf("apps: %v", err)
		return
	}
	for _, name := range slices.Sorted(maps.Keys(users)) {
		who := strings.Join(users[name], ", ")
		if externalAppStore.Exists(a.Layout, name) {
			continue
		}
		i := slices.IndexFunc(list, func(t templates.Template) bool { return t.Kind == templates.KindApp && t.Name == name })
		if i < 0 {
			continue
		}
		if _, _, err := a.InstallTemplate(ctx, TemplatePlan{Name: name, Template: list[i]}, nil, io.Discard); err != nil {
			logf("apps: installing %s, which %s use: %v", name, who, err)
			continue
		}
		if err := a.trustNow(name); err != nil {
			logf("apps: trusting %s: %v", name, err)
			continue
		}
		logf("apps: installed %s from %s, which %s use", name, list[i].ID, who)
	}
}

func (a *App) builtinPlugin(s DependentView) bool {
	return s.Kind == pluginKind && slices.ContainsFunc(a.builtin, func(p pluginapi.Plugin) bool { return p.Name == s.Name })
}
