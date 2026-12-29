package engine

import (
	"cmp"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (n *providerNode) row(set evaluating.Input[setProvider]) evaluating.Input[*Provider] {
	read := evaluating.Of4(&n.reading, &n.served, &n.usage, &n.usedBy, func(r *providerReading, served *servedRead, used *stamped[measured], by *pointers[string]) Provider {
		p := Provider{UsedBy: slices.Clone(by.each())}
		if r != nil {
			p.SignIn = ProviderSignIn{Own: r.signsItselfIn, SignedOut: r.state.SignIn != "", Unknown: r.state.SignIn == "" && !r.state.Problem.IsZero(), KeyStored: r.keyStored}
		}
		if served != nil {
			p.URL, p.Models = served.For, served.Value.Models
		}
		if used != nil {
			p.Usage = &used.Value.Report
		}
		return p
	})
	path := evaluating.Fixed(n.store.file(n.g.app.Layout, n.name))
	return evaluating.Of5(set, path, read, n.status, n.g.chosenName(), n.listed)
}

func (n *providerNode) listed(is setProvider, path string, p Provider, status *statustree.Status, chosen string) *Provider {
	if !is.loaded {
		return nil
	}
	servedAt := p.URL
	p.Name, p.Kind, p.Path, p.Enabled, p.InUse = n.name, settings.BackendKind(n.name), path, !is.off, chosen == n.name
	p.URL, p.Settings = "", []settings.State{}
	if is.def != nil {
		to := is.def.API
		p.Description, p.URL, p.Model, p.Context, p.App, p.KeepAlive, p.Settings = is.def.Description(), to.URL, to.Model, to.Context, to.App, to.KeepAlive, is.def.Set()
	}
	about := backendOver(n.name, p.To(), llm.Env{}).Info()
	p.Title, p.RunsOn, p.NoLimit, p.Experimental = cmp.Or(about.Title, n.name), about.RunsOn, about.NoLimit, about.Experimental
	if p.URL != servedAt {
		p.Models = nil
	}
	p.Problems, p.Checked = setupProblems(statustree.Reaching(status)), p.Enabled && status.Checked()
	if p.Health = runstatus.HealthNone; p.Checked {
		p.Health = status.Health()
	}
	return &p
}

func (g *graph) chosenName() evaluating.Input[string] {
	return evaluating.State(partOf((&configFile{}).Key(), "content"), func() string { return g.app.Settings().String(settings.BackendSetting) })
}
