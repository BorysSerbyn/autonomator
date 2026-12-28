package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type appAsked struct{ Name string }

func (c *Client) AppView(name string) (AppFacts, error) {
	return answered[AppFacts](c, &appAsked{name})
}

func (q *appAsked) answer(_ context.Context, g *graph) (any, error) {
	o, x, err := g.installationIn(Apps, q.Name)
	if err != nil {
		return AppFacts{}, err
	}
	v := o.(*ExternalApp).view(g.dependents())
	v.Source = x.Source()
	return v, nil
}

type appsListed struct{}

func (c *Client) ListExternalApps() (Listed[AppFacts], error) {
	return answered[Listed[AppFacts]](c, &appsListed{})
}

func (*appsListed) answer(_ context.Context, g *graph) (any, error) {
	users := g.dependents()
	return listedIn(g, func(e *ExternalApp, _ Installation) AppFacts { return e.view(users) })
}

func (s *appStore) inUse(g *graph, name string) error {
	n, there := g.at(s, name).(Dependency)
	if !there {
		return nil
	}
	if g.backend().needsRunning(name) {
		return said.Errorf("%s is needed by the model backend: change that first (`%s`)", name, said.Cmd("setup", "--backend"))
	}
	users := g.dependents().on(n)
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
	rd := n.assess()
	return !rd.broken() && n.enabled() && len(rd.untrusted) == 0
}
