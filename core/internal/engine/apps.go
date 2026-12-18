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

type appsAsked struct{ Names []string }

func (a *App) AppViews(names []string) ([]AppFacts, error) {
	return answered[[]AppFacts](a, &appsAsked{names})
}

func (a *App) AppView(name string) (AppFacts, error) { return first(a.AppViews([]string{name})) }

func (q *appsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	users := a.dependents()
	out := make([]AppFacts, len(q.Names))
	for i, name := range q.Names {
		out[i] = ExternalApp{name}.view(a, users)
	}
	return out, users.err
}

func (a *App) isOn(x *Automation) bool {
	rd := a.held().assess(x)
	return !rd.broken && rd.Config.Enabled && len(rd.untrusted()) == 0
}

func (s *appStore) inUse(a *App, name string) error {
	users := a.dependents()
	if by := namesOf(users.on(ExternalApp{name}), false); len(by) > 0 {
		return fmt.Errorf("%s is needed by %s: change them first", name, strings.Join(by, ", "))
	}
	if by := namesOf(users.on(ExternalApp{name}), true); len(by) > 0 {
		return fmt.Errorf("%s is held closed by %s: change them first", name, strings.Join(by, ", "))
	}
	return users.err
}

func (a *App) openAppsOf(ctx context.Context, plugin string) error {
	if len(appsNeededBy(a, plugin)) == 0 {
		return nil
	}
	_, err := answeredBy[bool](ctx, a, &pluginAppsAsked{Plugin: plugin})
	return err
}

func appsNeededBy(a *App, plugin string) []Resolvable {
	var out []Resolvable
	for _, n := range (Plugin{plugin}).Dependencies(a).needs(a) {
		if r, ok := n.Dependency.(Resolvable); ok && !n.Off {
			out = append(out, r)
		}
	}
	return out
}

type pluginAppsAsked struct{ Plugin string }

func (q *pluginAppsAsked) answer(ctx context.Context, g *graph) (any, error) {
	a := g.current()
	for _, r := range appsNeededBy(a, q.Plugin) {
		release, err := r.Resolve(ctx, a, false, claim{})
		if err != nil {
			return nil, err
		}
		release()
	}
	return true, nil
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
			for _, n := range x.Dependencies(a).needs(a) {
				needed[n.Dependency] = needed[n.Dependency] || !n.Off
			}
		}
	}
	for d, on := range needed {
		r, ok := d.(Resolvable)
		if !ok || !on || now.Sub(k.tried[d.Name()]) < appRetry || a.held().blocking(d) != nil {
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
