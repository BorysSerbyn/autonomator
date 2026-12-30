package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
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
	users, out := g.dependents(), Listed[AppFacts]{Rows: []AppFacts{}}
	for e := range installed[*ExternalApp](g) {
		if e.defined() != nil {
			out.Rows = append(out.Rows, e.view(users))
		} else {
			out.Broken = append(out.Broken, notLoaded(e)...)
		}
	}
	return out, nil
}

func (s *appStore) inUse(g *graph, name string) error {
	e, there := g.at(s, name).(*ExternalApp)
	if !there {
		return nil
	}
	for p := range g.providersSetUp() {
		if p.hasLine(line{e, false}) {
			return said.Errorf("%s is needed by the provider %s: change that first (`%s`), or remove it", name, p.name, said.Cmd("settings", "reset", settings.OfProvider(p.name, api.AppField)))
		}
	}
	users := g.dependents().on(e)
	if by := namesOf(users, false); len(by) > 0 {
		return fmt.Errorf("%s is needed by %s: change them first", name, strings.Join(by, ", "))
	}
	if by := namesOf(users, true); len(by) > 0 {
		return fmt.Errorf("%s is held closed by %s: change them first", name, strings.Join(by, ", "))
	}
	return nil
}

func (n *automation) keepsOpen(e *ExternalApp) bool {
	return hasBelow(n, line{e, false}) && n.isOn(&evaluating.Look{})
}

func (n *automation) isOn(look *evaluating.Look) bool {
	is := evaluating.NowIn(look, n.set)
	return is.enabled && is.wrong == nil && is.untrusted == nil && !reliesOnUntrustedOrUnread(look, n)
}

func reliesOnUntrustedOrUnread(look *evaluating.Look, n statustree.Node) bool {
	return slices.ContainsFunc(nodesBelow(n), func(b statustree.Node) bool {
		is, installed := b.(interface{ isUntrusted(*evaluating.Look) bool })
		return !takenIn(b) || installed && is.isUntrusted(look) || reliesOnUntrustedOrUnread(look, b)
	})
}
