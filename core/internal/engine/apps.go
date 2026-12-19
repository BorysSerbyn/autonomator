package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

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

func (n *automation) isOn() bool {
	if n.def.Load() == nil {
		return false
	}
	rd := n.assess()
	return !rd.broken() && rd.Config.Enabled && len(rd.untrusted) == 0
}

func (a *App) keptOpen(e *ExternalApp) bool {
	if vals, err := a.Settings(); err != nil || !vals.Bool("apps.keep-open") {
		return false
	}
	return slices.ContainsFunc(installed[*automation](a.graph), func(n *automation) bool {
		return n.isOn() && slices.ContainsFunc(needsBelow(n), func(nd need) bool { return nd.edge == edge{e, false} })
	})
}

func (e *ExternalApp) react(ctx context.Context, a *App) (bool, error) {
	if e.closed.Load() != nil {
		unguard, ok := a.claimsOn(e.name).TryGuard()
		if !ok {
			return false, nil
		}
		failed := e.openFailed.Load()
		a.reopenUnheld(ctx, e.name)
		unguard()
		return e.closed.Load() == nil || e.openFailed.Load() != failed, nil
	}
	running := e.running.Load()
	switch {
	case !a.keptOpen(e) || running != nil && *running:
		failed := e.openFailed.Load() != nil
		a.appOpened(e.name, nil)
		return failed, nil
	case running == nil || e.retryLater() || blocking(e) != nil:
		return false, nil
	}
	release, err := e.resolve(ctx, a, false, claim{})
	if err != nil {
		return true, err
	}
	release()
	return true, nil
}
