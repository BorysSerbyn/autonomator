package engine

import (
	"iter"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type providerDefinition struct{ providers.Definition }

func (*providerDefinition) Section() string { return Providers.section() }

type providerStore struct{ place }

func (s *providerStore) names(l Layout) ([]string, error) { return providers.Names(s.dir(l)) }

func (s *providerStore) onDisk(l Layout) func(name string) (string, error) {
	return func(name string) (string, error) { return providers.OnDisk(s.dir(l), name) }
}

func (s *providerStore) file(l Layout, name string) string { return providers.Path(s.dir(l), name) }

func (s *providerStore) read(l Layout, name string) (Definition, error) {
	d, err := providers.ReadIn(s.dir(l), name)
	if err != nil {
		return nil, err
	}
	return &providerDefinition{d}, nil
}

func (s *providerStore) remove(l Layout, name string) error { return providers.Delete(s.dir(l), name) }

func (s *providerStore) node(name string) definedByFile {
	n := &providerNode{}
	n.store, n.name = Providers, name
	return n
}

func (s *providerStore) installFix(name string) said.Text { return said.T(addsProvider(name)) }

type providerNode struct {
	fromFileWith[providerDefinition, *providerDefinition]
	paused state.Value[pause]
	former state.Value[[]string]

	reading       state.Value[providerReading]
	cli           state.Value[llm.InstalledCLI]
	signedOut     state.Value[stamped[said.Text]]
	served        state.Value[servedRead]
	usage         state.Value[stamped[measured]]
	seen          state.NamedValue[usage.Windows]
	hitUnrecorded state.NamedValue[usage.Windows]
	set           *evaluating.Output[setProvider]
	row           *evaluating.Output[*Provider]
	usageReader   *Sensor
}

type servedRead = stamped[llm.Served]

func (n *providerNode) env() llm.Env {
	e := n.g.app.LLMEnv()
	e.KnownCLI = n.cli.Load()
	return e
}

func cliIsMissing(is *llm.InstalledCLI, off *pause) bool { return off == nil && is.Missing() }

func (n *providerNode) missesItsCLI() bool { return cliIsMissing(n.cli.Load(), n.paused.Load()) }

func (g *graph) aProvidersCLIIsMissing() evaluating.Input[bool] {
	each := alongWhatExists(g, func(n *providerNode) evaluating.Input[bool] {
		return evaluating.Of2(&n.cli, &n.paused, cliIsMissing)
	})
	return evaluating.Of1(each, func(missing []bool) bool { return slices.Contains(missing, true) })
}

const providerKey = "provider:"

func (n *providerNode) Key() string { return providerKey + n.name }

func (n *providerNode) belowTheApp() placeBelowTheApp { return amongItsParts.onlyIf(n.present()) }

func (n *providerNode) decidesWhatOthersSay() {}

func (n *providerNode) pausing() *state.Value[pause] { return &n.paused }

type savedProvider struct {
	Paused *pause   `json:"paused,omitempty"`
	Keys   []string `json:"keys,omitempty"`
}

func (n *providerNode) saved() any {
	v := savedProvider{Paused: n.paused.Load(), Keys: n.ownSecrets()}
	if v.Paused == nil && len(v.Keys) == 0 {
		return nil
	}
	return v
}

func (n *providerNode) restore(w state.Write, states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedProvider](states, key)
	n.paused.Store(w, v.Paused)
	n.hadKeys(w, v.Keys)
	return err
}

func (n *providerNode) take(w state.Write, x Definition, why *unloaded) {
	had := n.ownSecrets()
	n.fromFileWith.take(w, x, why)
	n.hadKeys(w, had)
}

func (n *providerNode) hadKeys(w state.Write, keys []string) {
	if len(keys) == 0 {
		n.former.Store(w, nil)
		return
	}
	n.former.Store(w, &keys)
}

func (n *providerNode) formerKeys() []string {
	if had := n.former.Load(); had != nil {
		return slices.Clone(*had)
	}
	return nil
}

func (n *providerNode) keysNoLongerUsed() []string {
	now := n.keysNow()
	return slices.DeleteFunc(n.formerKeys(), func(key string) bool { return slices.Contains(now, key) })
}

type formerKeysDeleted struct{ of *providerNode }

func (c *formerKeysDeleted) apply(w state.Write, _ *graph) error {
	c.of.former.Store(w, nil)
	return nil
}

func (g *graph) provider(name string) *providerNode {
	n, _ := g.fromFileAt(Providers, name).(*providerNode)
	return n
}

func (g *graph) providersSetUp() iter.Seq[*providerNode] { return installed[*providerNode](g) }

func (n *providerNode) signIns() (list []signin.SignIn) {
	if def := n.definition.Load(); def != nil {
		for _, key := range registry.Of(n.name, def.API, n.g.app.LLMEnv()).Keys() {
			list = append(list, signin.With(key))
		}
	}
	return list
}

func (n *providerNode) ownSecrets() []string {
	keys := append(n.keysNoLongerUsed(), n.keysNow()...)
	slices.Sort(keys)
	return keys
}

func (n *providerNode) keysNow() (keys []string) {
	for _, is := range n.signIns() {
		for _, sec := range is.Secrets {
			keys = append(keys, sec.Key)
		}
	}
	return keys
}

func (n *providerNode) appThatServesIt() string {
	if def := n.definition.Load(); def != nil {
		return registry.Of(n.name, def.API, n.g.app.LLMEnv()).App()
	}
	return ""
}

func (n *providerNode) standsOn() []string { return []string{appKey + n.appThatServesIt()} }

func (n *providerNode) needs() (out Dependencies) {
	if app := n.appThatServesIt(); app != "" && n.enabled() {
		out.Add(appKey+app, false)
	}
	return out
}

func (n *providerNode) Implies() desired.Says {
	says := desired.Says{}.Needing(n.needs()...)
	for _, is := range n.signIns() {
		says.Implies = append(says.Implies, signInKey+is.Name)
	}
	return says
}
