package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type readOfAProvider struct {
	reading *providerReading
	served  *servedRead
	usage   *stamped[measured]
}

func (n *providerNode) asRow() evaluating.Function[*Provider] {
	read := evaluating.Of3(&n.reading, &n.served, &n.usage, func(r *providerReading, served *servedRead, used *stamped[measured]) readOfAProvider {
		return readOfAProvider{r, served, used}
	})
	path := evaluating.Fixed(n.store.file(n.g.app.Layout, n.name))
	return evaluating.Of4(n.set, path, read, n.status, n.listed)
}

func (n *providerNode) listed(is setProvider, path string, read readOfAProvider, status *statustree.Status) *Provider {
	if !is.loaded {
		return nil
	}
	p := Provider{Name: n.name, Path: path, Enabled: !is.off, Settings: []settings.State{}}
	if is.def != nil {
		to := is.def.API
		p.Description, p.URL, p.Model, p.Context, p.App, p.KeepAlive, p.Settings = is.def.Description(), to.URL, to.Model, to.Context, to.App, to.KeepAlive, is.def.Settings.States()
	}
	on := registry.Of(n.name, p.To(), llm.Env{})
	about := on.Info()
	p.Title, p.RunsOn, p.NoLimit, p.Experimental, p.Efforts = titleOf(n.name, p.To()), about.RunsOn, about.NoLimit, about.Experimental, on.Able().Efforts()
	_, p.SignIn.Own = on.(llm.SignsItselfIn)
	p.SignIn.NeedsKey = llm.NeedsAKey(on)
	if r := read.reading; r != nil {
		p.SignIn.SignedOut, p.SignIn.Unknown, p.SignIn.KeyStored = r.state.SignIn != "", r.unreadSignIn, r.keyStored
	}
	if read.usage != nil {
		p.Usage = &read.usage.Value.Report
	}
	p.TooSmallToAsk = !llm.AsksOutcome(on.Able())
	p.served = read.served.readOf(p.URL)
	p.Models = slices.Concat(about.Models, p.served.Names())
	p.Problems, p.Checked = setupProblems(statustree.Reaching(status)), p.Enabled && status.Checked()
	if p.Health = runstatus.HealthNone; p.Checked {
		p.Health = status.Health()
	}
	return &p
}
