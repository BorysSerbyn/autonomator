package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func (n *providerNode) asRow(set evaluating.Input[setProvider]) evaluating.Function[*Provider] {
	read := evaluating.Of4(&n.reading, &n.served, &n.usage, &n.usedBy, func(r *providerReading, served *servedRead, used *stamped[measured], by *pointers[string]) Provider {
		p := Provider{UsedBy: slices.Clone(by.each())}
		if r != nil {
			p.SignIn = ProviderSignIn{Own: r.signsItselfIn, SignedOut: r.state.SignIn != "", Unknown: r.unreadSignIn, KeyStored: r.keyStored}
		}
		if served != nil {
			p.URL, p.served = served.For, served.Value
		}
		if used != nil {
			p.Usage = &used.Value.Report
		}
		return p
	})
	path := evaluating.Fixed(n.store.file(n.g.app.Layout, n.name))
	return evaluating.Of4(set, path, read, n.status, n.listed)
}

func (n *providerNode) listed(is setProvider, path string, p Provider, status *statustree.Status) *Provider {
	if !is.loaded {
		return nil
	}
	servedAt := p.URL
	p.Name, p.Kind, p.Path, p.Enabled = n.name, settings.BackendKind(n.name), path, !is.off
	p.URL, p.Settings = "", []settings.State{}
	if is.def != nil {
		to := is.def.API
		p.Description, p.URL, p.Model, p.Context, p.App, p.KeepAlive, p.Settings = is.def.Description(), to.URL, to.Model, to.Context, to.App, to.KeepAlive, is.def.Set()
	}
	on := backendOver(n.name, p.To(), llm.Env{})
	about := on.Info()
	p.Title, p.RunsOn, p.NoLimit, p.Experimental, p.Efforts = titleOf(n.name, p.To()), about.RunsOn, about.NoLimit, about.Experimental, on.Able().Efforts()
	p.TooSmallToAsk = !llm.AsksOutcome(on.Able())
	if p.URL != servedAt {
		p.served = llm.Served{}
	}
	p.Models = slices.Concat(about.Models, p.served.Names())
	p.Problems, p.Checked = setupProblems(statustree.Reaching(status)), p.Enabled && status.Checked()
	if p.Health = runstatus.HealthNone; p.Checked {
		p.Health = status.Health()
	}
	return &p
}
