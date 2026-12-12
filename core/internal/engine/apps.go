package engine

import (
	"context"
	"errors"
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
	dependents := make([]Installation, 0, len(all)+len(ws))
	for _, x := range all {
		dependents = append(dependents, x)
	}
	for _, w := range ws {
		dependents = append(dependents, StreamInstallation(w))
	}
	needs, holds = map[string][]string{}, map[string][]string{}
	for _, x := range dependents {
		on, off := appsIn(x.Dependencies(a).walk(a))
		for _, n := range on {
			needs[n] = append(needs[n], x.Name())
		}
		for _, n := range off {
			holds[n] = append(holds[n], x.Name())
		}
	}
	for _, users := range needs {
		slices.Sort(users)
	}
	return needs, holds, nil
}

func (a *App) AppView(name string) AppView {
	v := ExternalApp{name}.View(a)
	needs, _, _ := a.appUsers()
	v.NeededBy = needs[name]
	return v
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
	for _, d := range p.Apps {
		if d.Off || len(d.Tools) > 0 {
			continue
		}
		if err := a.OpenExternalApp(ctx, d.Name); err != nil {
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
	var needed []string
	for _, x := range all {
		if a.isOn(x) {
			on, _ := appsIn(x.Dependencies(a).walk(a))
			needed = append(needed, on...)
		}
	}
	slices.Sort(needed)
	for _, app := range slices.Compact(needed) {
		n := ExternalApp{app}
		if now.Sub(k.tried[app]) < appRetry || n.Unmet(a, false) != nil {
			continue
		}
		release, _, err := n.Resolve(ctx, a, false, claim{})
		switch {
		case errors.As(err, new(waitError)):
		case err != nil:
			k.tried[app] = now
			logf("apps: %v", err)
		default:
			release()
		}
	}
}
