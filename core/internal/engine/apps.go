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
	a := g.app
	users := g.dependents()
	out := make([]AppFacts, len(q.Names))
	for i, name := range q.Names {
		out[i] = g.externalApp(name).view(a, users)
	}
	return out, nil
}

func (a *App) ListExternalApps() (Listed[AppFacts], error) { return listedBy[AppFacts](a, Apps) }

func (s *appStore) listed(g *graph) (any, error) {
	users := g.dependents()
	return listedIn(g, s, func(e *ExternalApp, _ Installation) AppFacts { return e.view(g.app, users) })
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

func (n *automation) keepsOpen(e *ExternalApp) bool {
	return n.isOn() && slices.ContainsFunc(needsBelow(n), func(nd need) bool { return nd.edge == edge{e, false} })
}

func (n *automation) isOn() bool {
	if n.def() == nil {
		return false
	}
	rd := n.assess()
	return !rd.broken() && rd.Config.Enabled && len(rd.untrusted) == 0
}
