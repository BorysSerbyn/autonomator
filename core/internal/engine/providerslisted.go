package engine

import (
	"context"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func (n *appNode) listsProviders(g *graph) {
	each := alongWhatExists(g, func(x *providerNode) evaluating.Input[*Provider] { return x.row })
	n.listable = g.evaluator(n, "what prompts can run on", evaluating.Of1(each, whatCanBeListed))
	apps := alongWhatExists(g, func(x *ExternalApp) evaluating.Input[string] { return evaluating.Fixed(x.Name()) })
	rows := evaluating.Of2(each, apps, func(all []*Provider, apps []string) []Provider {
		out := []Provider{}
		for _, p := range all {
			if p != nil {
				is := *p
				is.Apps = apps
				out = append(out, is)
			}
		}
		return out
	})
	n.providers = g.evaluator(n, "the providers", evaluating.Of2(rows, n.today, asOf[[]Provider]))
	g.letsFollow(askProviders, n, n.providers, allOfIt)
	n.used = g.evaluator(n, "how much is used", evaluating.Of2(rows, n.today, howMuchIsUsed))
	g.letsFollow(askUsage, n, n.used, allOfIt)
}

func (g *graph) providersNow() ([]Provider, error) {
	is, err := outputNow(g, g.theApp().providers)
	if err != nil {
		return nil, err
	}
	return is.Is, nil
}

func (g *graph) providerRow(name string) (Provider, error) {
	all, err := g.providersNow()
	if err != nil {
		return Provider{}, err
	}
	i := slices.IndexFunc(all, func(p Provider) bool { return p.Name == name })
	if i < 0 {
		return Provider{}, g.missing(Providers, name)
	}
	return all[i], nil
}

func (c *Client) Providers() ([]Provider, error) {
	return answered[[]Provider](c, &providersListed{})
}

func (c *Client) WatchProviders(ctx context.Context, each func(AsOf[[]Provider], error)) {
	followAll(ctx, c, askProviders, each)
}

func (g *graph) checksProviders(ctx context.Context, name string) ([]Provider, error) {
	if err := g.settle(ctx); err != nil {
		return nil, err
	}
	var each []*providerNode
	for n := range g.providersSetUp() {
		if name == "" && n.enabled() || name == n.name {
			each = append(each, n)
		}
	}
	if name != "" && len(each) == 0 {
		return nil, g.missing(Providers, name)
	}
	if err := g.run(ctx, checkersOf(each)...); err != nil {
		return nil, err
	}
	if err := g.looksAgainForCLIs(ctx); err != nil {
		return nil, err
	}
	for _, checks := range []func(*providerNode) Hook{
		func(n *providerNode) Hook { return n.asker },
		func(n *providerNode) Hook { return n.counter },
	} {
		var hooks []Hook
		for _, n := range each {
			hooks = append(hooks, checks(n))
		}
		if err := g.run(ctx, hooks...); err != nil {
			return nil, err
		}
	}
	if name == "" {
		return g.providersNow()
	}
	p, err := g.providerRow(name)
	return []Provider{p}, err
}

type providersListed struct{}

func (*providersListed) answer(_ context.Context, g *graph) (any, error) { return g.providersNow() }

func howMuchIsUsed(all []Provider, day time.Time) *AsOf[usage.Report] {
	return asOf(mostUsed(slices.DeleteFunc(slices.Clone(all), func(p Provider) bool { return !p.Enabled })), day)
}

func mostUsed(all []Provider) usage.Report {
	is := usage.Report{Kind: usage.KindNone, Windows: []usage.Window{}}
	most := -1
	for _, p := range all {
		if p.Usage == nil {
			continue
		}
		by := 2 * len(p.UsedBy)
		if p.Usage.Kind != usage.KindNone {
			by++
		}
		if by > most {
			is, most = *p.Usage, by
			is.Provider = p.Name
		}
	}
	return is
}

func checkersOf(each []*providerNode) (hooks []Hook) {
	for _, n := range each {
		hooks = append(hooks, n.checker)
	}
	return hooks
}

func (g *graph) looksAgainForCLIs(ctx context.Context) error {
	var missing []*providerNode
	for n := range g.providersSetUp() {
		if n.missesItsCLI() {
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	g.usesTheLoginPath(ctx)
	return g.run(ctx, checkersOf(missing)...)
}
