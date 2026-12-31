package engine

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

type providerOffer struct {
	name, title string
	to          api.Connection
	served      llm.Served
	notAdded    bool
}

type offeredProvider struct {
	name    string
	enabled bool
	runs    *providerOffer
}

func (o providerOffer) running(model string) llm.Able {
	return registry.Of(o.name, withModel(o.to, model), llm.Env{}).Able()
}

func (o providerOffer) exactly(model string) (string, error) {
	name, err := o.running(model).RunsOn(model)
	if err != nil || name == "" {
		return name, err
	}
	id, err := o.served.Exactly(name)
	if err != nil {
		return "", fmt.Errorf("%s %w", o.title, err)
	}
	return id, nil
}

func (o providerOffer) has(model string) bool {
	name, err := o.running(model).RunsOn(model)
	return err == nil && o.served.Has(name)
}

func notSetUp(name string) providerOffer {
	to := api.Connection{URL: knownAs(name).URL, Model: knownAs(name).Model}
	return providerOffer{name: name, title: titleOf(name, to), to: to, notAdded: true}
}

type listable struct {
	providerOffer
	enabled  bool
	health   runstatus.Health
	problems []SetupProblem
}

func whatCanBeListed(rows []*Provider) (all []listable) {
	for _, p := range rows {
		if p != nil {
			all = append(all, listable{providerOffer{name: p.Name, title: p.Title, to: p.To(), served: p.served}, p.Enabled, p.Health, p.Problems})
		}
	}
	slices.SortFunc(all, func(x, y listable) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.title), strings.ToLower(y.title)), strings.Compare(x.name, y.name))
	})
	return all
}

func withModel(to api.Connection, model string) api.Connection {
	to.Model = cmp.Or(model, to.Model)
	return to
}

func titleOf(name string, to api.Connection) string {
	return cmp.Or(registry.Of(name, to, llm.Env{}).Info().Title, name)
}

func ProviderTitle(name string) string {
	return cmp.Or(knownAs(name).Title, api.NotHere(name), titleOf(name, api.Connection{}))
}

func addsProvider(name string) said.Part {
	add := []string{"add", name}
	if providers.TakesAURL(name) {
		add = append(add, cmp.Or(knownAs(name).URL, "<url>"))
	}
	return said.Cmd("providers", add...)
}

func listsProviders(of string) said.Part {
	return said.Cmd("settings", "set", automations.Key(of, settings.LLMProvidersField), "<providers>")
}

func knownAs(name string) api.KnownAPI {
	for _, known := range api.KnownAPIs {
		if known.Connection == name {
			return known
		}
	}
	return api.KnownAPI{}
}
