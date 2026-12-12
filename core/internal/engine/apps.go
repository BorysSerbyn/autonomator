package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

const appRetry = 5 * time.Minute

func (a *App) appUsers() (needs, holds map[string][]string, err error) {
	all, err := a.runnables()
	if err != nil {
		return nil, nil, err
	}
	ws, _, err := a.Streams()
	if err != nil {
		return nil, nil, err
	}
	dependents := make([]Dependent, 0, len(all)+len(ws))
	for _, x := range all {
		dependents = append(dependents, x)
	}
	for _, w := range ws {
		dependents = append(dependents, StreamInstallation(w))
	}
	needs, holds = map[string][]string{}, map[string][]string{}
	for _, x := range dependents {
		deps := x.Dependencies(a)
		if h, ok := x.(*Hook); ok {
			deps = h.action.dependencies(a)
		}
		needed, held := appsIn(deps)
		for _, n := range needed {
			needs[n] = append(needs[n], x.Name())
		}
		for _, n := range held {
			holds[n] = append(holds[n], x.Name())
		}
	}
	for _, users := range needs {
		slices.Sort(users)
	}
	return needs, holds, nil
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
		needs, holds, err := a.appUsers()
		if by := needs[name]; len(by) > 0 {
			return fmt.Errorf("%s is needed by %s: change them first", name, strings.Join(by, ", "))
		}
		if by := holds[name]; len(by) > 0 {
			return fmt.Errorf("%s is held closed by %s: change them first", name, strings.Join(by, ", "))
		}
		return err
	}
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
	all, err := a.runnables()
	if err != nil {
		logf("apps: %v", err)
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tried == nil {
		k.tried = map[string]time.Time{}
	}
	for _, x := range all {
		if now.Sub(k.tried[x.Name()]) < appRetry || !a.isOn(x) || len(unmetOf(a, x)) > 0 {
			continue
		}
		for _, step := range meeting(ctx, a, claim{}, x.Dependencies(a)) {
			if release, _, err := step(); err != nil {
				k.tried[x.Name()] = now
				logf("apps: %v", err)
			} else {
				release()
			}
		}
	}
}
