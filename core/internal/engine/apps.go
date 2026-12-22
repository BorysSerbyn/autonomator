package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

type appAsked struct{ Name string }

func (a *App) AppView(name string) (AppFacts, error) {
	return answered[AppFacts](a, &appAsked{name})
}

func (q *appAsked) answer(_ context.Context, g *graph) (any, error) {
	x, err := g.app.find(Apps, q.Name)
	if err != nil {
		return AppFacts{}, err
	}
	v := g.externalApp(q.Name).view(g.app, g.dependents())
	v.Source = x.Source()
	return v, nil
}

type appsListed struct{}

func (a *App) ListExternalApps() (Listed[AppFacts], error) {
	return answered[Listed[AppFacts]](a, &appsListed{})
}

func (*appsListed) answer(_ context.Context, g *graph) (any, error) {
	users := g.dependents()
	return listedIn(g, Apps, func(e *ExternalApp, _ Installation) AppFacts { return e.view(g.app, users) })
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
