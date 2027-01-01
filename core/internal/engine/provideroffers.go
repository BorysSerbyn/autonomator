package engine

import (
	"cmp"
	"context"
	"errors"
	"os/exec"
	"slices"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func (g *graph) providerOffers(ctx context.Context) ProviderOffers {
	_ = g.settle(ctx)
	each := make([]ProviderOffer, 0, len(registry.Names())+len(api.KnownAPIs))
	var looks []func(*ProviderOffer)
	for _, b := range registry.All(g.app.LLMEnv()) {
		about := b.Info()
		o := ProviderOffer{Name: b.Name(), Title: about.Title, About: about.About, NoLimit: about.NoLimit, Experimental: about.Experimental}
		if n := g.provider(b.Name()); n != nil {
			o.Added = []string{n.name}
		} else if err := g.app.providerNameFree(b.Name()); err != nil {
			o.NameProblem = err.Error()
		}
		each = append(each, o)
		looks = append(looks, func(o *ProviderOffer) {
			_, err := b.New()
			_, o.NotInstalled = errors.AsType[*llm.NotInstalledError](err)
			o.State = llm.StateOf(b, func(own llm.SignsItselfIn) said.Text { return own.SignedOut(ctx) })
		})
	}
	for _, known := range api.KnownAPIs {
		on := registry.Of(known.Connection, api.Connection{URL: known.URL}, llm.Env{})
		each = append(each, ProviderOffer{Name: g.freeName(known.Connection), URL: known.URL, App: known.Needs(), Title: known.Title, About: known.Pitch,
			Experimental: on.Info().Experimental, NeedsKey: llm.NeedsAKey(on), Added: g.providersOver(known)})
		looks = append(looks, func(o *ProviderOffer) {
			if o.App != "" {
				_, err := exec.LookPath(o.App)
				o.AppInstalled = err == nil
			} else if !o.NeedsKey {
				o.Served = servedWithNoKey(ctx, o.Name, o.URL)
			}
		})
	}
	lookAt := func(are func(ProviderOffer) bool) {
		var looking sync.WaitGroup
		for i, look := range looks {
			if are(each[i]) {
				looking.Go(func() { look(&each[i]) })
			}
		}
		looking.Wait()
	}
	for i, o := range each {
		each[i].Settings = providers.SettingsOfNew(o.Name, o.URL)
	}
	lookAt(func(ProviderOffer) bool { return true })
	notInstalled := func(o ProviderOffer) bool { return o.NotInstalled }
	if slices.ContainsFunc(each, notInstalled) {
		g.usesTheLoginPath(ctx, aCheck.to(g.loginShell()))
		lookAt(notInstalled)
	}
	_, unfit := g.lackingAProvider().apart(g.offeredProviders())
	return ProviderOffers{each, unfit}
}

func servedWithNoKey(ctx context.Context, name, url string) llm.Served {
	if on, serves := registry.Of(name, api.Connection{URL: url}, llm.Env{Secrets: secrets.NewMemory()}).(llm.ServesModels); serves {
		return whatItServes(ctx, on)
	}
	return llm.Served{}
}

func (g *graph) freeName(name string) string {
	return providers.Free(name, func(name string) bool { return g.provider(name) != nil || g.app.providerNameFree(name) != nil })
}

func (g *graph) providersOver(known api.KnownAPI) (names []string) {
	for n := range g.providersSetUp() {
		if def := n.definition.Load(); def != nil && known.Is(def.API) {
			names = append(names, n.name)
		}
	}
	return names
}

func (g *graph) triesServer(ctx context.Context, url, name string) (ServerTried, error) {
	at := api.OpenAICompat{BaseURL: url}
	if err := at.CheckURL(); err != nil {
		return ServerTried{}, err
	}
	_ = g.settle(ctx)
	is := ServerTried{URL: url, Host: at.Host(), Name: cmp.Or(name, g.freeName(providers.NameFor(url))), Added: g.providersOver(api.KnownAPI{URL: url})}
	if err := g.app.providerNameFree(is.Name); err != nil {
		is.NameProblem = err.Error()
	} else if g.provider(is.Name) != nil {
		is.NameProblem = "there's already a provider called " + is.Name
	}
	is.NeedsKey = llm.NeedsAKey(registry.Of(is.Name, api.Connection{URL: url}, llm.Env{}))
	is.Served, is.Settings = servedWithNoKey(ctx, is.Name, url), providers.SettingsOfNew(is.Name, url)
	return is, nil
}
