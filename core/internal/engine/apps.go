package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const appRetry = 5 * time.Minute

func (a *App) AppViews(names []string) ([]AppView, error) {
	users, err := a.dependents()
	out := make([]AppView, len(names))
	for i, name := range names {
		out[i] = ExternalApp{name}.View(a)
		out[i].NeededBy = users.of(ExternalApp{name}, false)
	}
	return out, err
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
		users, err := a.dependents()
		if by := users.of(ExternalApp{name}, false); len(by) > 0 {
			return fmt.Errorf("%s is needed by %s: change them first", name, strings.Join(by, ", "))
		}
		if by := users.of(ExternalApp{name}, true); len(by) > 0 {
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
	needed := map[Dependency]bool{}
	for _, x := range all {
		if a.isOn(x) {
			for _, n := range x.Dependencies(a).walk(a) {
				needed[n.Dependency] = needed[n.Dependency] || !n.Off
			}
		}
	}
	for d, on := range needed {
		r, ok := d.(Resolvable)
		if !ok || !on || now.Sub(k.tried[d.Name()]) < appRetry || d.Unmet(a, false) != nil {
			continue
		}
		release, _, err := r.Resolve(ctx, a, false, claim{})
		switch {
		case errors.As(err, new(waitError)):
		case err != nil:
			k.tried[d.Name()] = now
			logf("apps: %v", err)
		default:
			release()
		}
	}
}
