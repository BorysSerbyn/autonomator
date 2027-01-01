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
		if p.appThatServesIt() == name {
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

type keepsOpen interface {
	statustree.Node
	keepsOpen() evaluating.Input[bool]
}

func (g *graph) appsKeptOpen() evaluating.Function[[]keepsAppsOpen] {
	return evaluating.Of1(alongWhatExists(g, func(n keepsOpen) evaluating.Input[[]keepsAppsOpen] {
		return evaluating.Each(appsBelow(n), func(apps []string) []evaluating.Input[keepsAppsOpen] {
			if len(apps) == 0 {
				return nil
			}
			return []evaluating.Input[keepsAppsOpen]{evaluating.Of1(n.keepsOpen(), func(does bool) keepsAppsOpen {
				if !does {
					return keepsAppsOpen{}
				}
				return keepsAppsOpen{n.Key(), apps}
			})}
		})
	}), func(each [][]keepsAppsOpen) []keepsAppsOpen { return slices.Concat(each...) })
}

func (e *ExternalApp) keptOpenFor() evaluating.Input[[]string] {
	return evaluating.Of1(e.g.theApp().keptOpen, func(all []keepsAppsOpen) (by []string) {
		for _, is := range all {
			if slices.Contains(is.apps, e.Key()) {
				by = append(by, is.by)
			}
		}
		return by
	})
}

func appsBelow(n statustree.Node) evaluating.Input[[]string] {
	of, tended := n.(thing)
	if !tended {
		return evaluating.Fixed[[]string](nil)
	}
	return evaluating.Of1(evaluating.Each(&of.tendedBy().lines, func(along *pointers[line]) (each []evaluating.Input[[]string]) {
		for _, l := range along.each() {
			if _, is := l.to.(*ExternalApp); is && !l.off {
				each = append(each, evaluating.Fixed([]string{l.to.Key()}))
			}
			if !standsOnItsOwn(l.to) {
				each = append(each, appsBelow(l.to))
			}
		}
		return each
	}), func(each [][]string) []string { return slices.Concat(each...) })
}

func (n *automation) keepsOpen() evaluating.Input[bool] {
	return evaluating.Of2(n.status, n.g.settings(), func(is *statustree.Status, set settings.Values) bool {
		shown := is.Shows.(automationShown)
		return set.Bool("apps.keep-open") && shown.readiness(is).isOn() && allTakenIn(shown.runNeeds, is.Below)
	})
}

func (n *providerNode) keepsOpen() evaluating.Input[bool] { return evaluating.Fixed(true) }
