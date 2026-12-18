package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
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
		out[i] = g.externalApp(name).view(a, users)
	}
	return out, nil
}

func (n *automation) isOn() bool {
	if n.def.Load() == nil {
		return false
	}
	rd := n.assess()
	return !rd.broken() && rd.Config.Enabled && len(rd.untrusted) == 0
}

func (s *appStore) inUse(name string, users []DependentFacts) error {
	if by := namesOf(users, false); len(by) > 0 {
		return fmt.Errorf("%s is needed by %s: change them first", name, strings.Join(by, ", "))
	}
	if by := namesOf(users, true); len(by) > 0 {
		return fmt.Errorf("%s is held closed by %s: change them first", name, strings.Join(by, ", "))
	}
	return nil
}

func (a *App) openPluginApps(ctx context.Context, plugin string) error {
	p, _ := known(a.graph, &Plugin{name: plugin})
	for _, n := range needsBelow(p) {
		if n.off {
			continue
		}
		release, err := n.to.resolve(ctx, a, false, claim{})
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
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tried == nil {
		k.tried = map[string]time.Time{}
	}
	needed := map[Dependency]bool{}
	for _, n := range installed[*automation](a.graph) {
		if n.isOn() {
			for _, e := range needsBelow(n) {
				needed[e.to] = needed[e.to] || !e.off
			}
		}
	}
	for _, e := range allKept[*ExternalApp](a.graph) {
		if !needed[e] && e.openFailed.Load() != nil {
			a.openFailed(e.name, nil)
		}
	}
	for d, on := range needed {
		if !on || now.Sub(k.tried[d.Key()]) < appRetry || blocking(d) != nil {
			continue
		}
		release, err := d.resolve(ctx, a, false, claim{})
		switch {
		case errors.As(err, new(waitError)):
		case err != nil:
			k.tried[d.Key()] = now
			logf("apps: %v", err)
			why := reopenWhy(d.Name(), err)
			a.openFailed(d.Name(), &why)
		default:
			release()
			a.openFailed(d.Name(), nil)
		}
	}
	return nil
}

type appOpenFailed struct {
	Name string
	Why  *said.Text
}

func (c *appOpenFailed) Apply(g *graph) error {
	keep(g, &ExternalApp{name: c.Name}).openFailed.Store(c.Why)
	return nil
}

func (a *App) openFailed(name string, why *said.Text) {
	if was := a.graph.externalApp(name).openFailed.Load(); was == nil && why == nil {
		return
	}
	if err := a.change(&appOpenFailed{Name: name, Why: why}); err != nil {
		logf("apps: %s: %v", name, err)
	}
}
