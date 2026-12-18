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

type appsAsked struct{ Names []string }

func (a *App) AppViews(names []string) ([]AppFacts, error) {
	return answered[[]AppFacts](a, &appsAsked{names})
}

func (a *App) AppView(name string) (AppFacts, error) { return first(a.AppViews([]string{name})) }

func (q *appsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	users := g.dependents()
	out := make([]AppFacts, len(q.Names))
	for i, name := range q.Names {
		out[i] = ExternalApp{name}.view(a, users)
	}
	return out, nil
}

func (a *App) isOn(x *Automation) bool {
	rd := a.graph.assess(x)
	return !rd.broken() && rd.Config.Enabled && len(rd.untrusted) == 0
}

func (s *appStore) inUse(a *App, name string) error {
	v, err := a.AppView(name)
	if err != nil {
		return err
	}
	if by := namesOf(v.Dependents, false); len(by) > 0 {
		return fmt.Errorf("%s is needed by %s: change them first", name, strings.Join(by, ", "))
	}
	if by := namesOf(v.Dependents, true); len(by) > 0 {
		return fmt.Errorf("%s is held closed by %s: change them first", name, strings.Join(by, ", "))
	}
	return nil
}

func needsApps(a *App, plugin string) bool {
	return slices.ContainsFunc((Plugin{plugin}).Dependencies(a), func(r row) bool {
		switch r.Dependency.(type) {
		case ExternalApp, Plugin:
			return !r.Off
		}
		return false
	})
}

func (a *App) openPluginApps(ctx context.Context, plugin string) error {
	for _, n := range needsBelow(a.graph.object(Plugin{plugin})) {
		r, ok := n.Dependency().(Resolvable)
		if !ok || n.off {
			continue
		}
		release, err := r.Resolve(ctx, a, false, claim{})
		if err != nil {
			return err
		}
		release()
	}
	return nil
}

type appKeeper struct {
	mu    sync.Mutex
	tried map[string]time.Time
}

func (k *appKeeper) keep(ctx context.Context, a *App, now time.Time) error {
	vals, err := a.Settings()
	if err != nil || !vals.Bool("apps.keep-open") {
		return err
	}
	all, _, err := a.Runnables()
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tried == nil {
		k.tried = map[string]time.Time{}
	}
	needed := map[Dependency]bool{}
	for _, x := range all {
		if a.isOn(x) {
			for _, n := range needsBelow(a.graph.automation(x.Name())) {
				needed[n.Dependency()] = needed[n.Dependency()] || !n.off
			}
		}
	}
	for d, on := range needed {
		r, ok := d.(Resolvable)
		if !ok || !on || now.Sub(k.tried[d.Name()]) < appRetry || blocking(a.graph.object(d)) != nil {
			continue
		}
		release, err := r.Resolve(ctx, a, false, claim{})
		switch {
		case errors.As(err, new(waitError)):
		case err != nil:
			k.tried[d.Name()] = now
			logf("apps: %v", err)
		default:
			release()
		}
	}
	return nil
}
