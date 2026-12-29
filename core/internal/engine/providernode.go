package engine

import (
	"iter"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/providers"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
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

func (s *providerStore) installFix(name string) said.Text {
	if providers.Nameable(name) != nil {
		return said.T("choose another backend: `", said.Cmd("setup", "--backend"), "`, or `", said.Cmd("settings", "set", settings.BackendSetting, "<backend>"), "`")
	}
	add := []string{"add", name}
	if settings.BackendKind(name) == settings.ModelAPI {
		add = append(add, "<url>")
	}
	return said.T("add it: `", said.Cmd("providers", add...), "`, or choose another backend: `", said.Cmd("settings", "set", settings.BackendSetting, "<backend>"), "`")
}

func (s *providerStore) inUse(g *graph, name string) error {
	if g.app.Settings().String(settings.BackendSetting) == name {
		return said.Errorf("%s is what your prompts run on: choose another first (`%s`), or none (`%s`)", name, said.Cmd("setup", "--backend"), said.Cmd("settings", "reset", settings.BackendSetting))
	}
	return nil
}

type providerNode struct {
	fromFileWith[providerDefinition, *providerDefinition]
	paused value[pause]
	former value[[]string]

	reading value[providerReading]
	served  value[servedRead]
	usage   value[stamped[measured]]
	usedBy  value[pointers[string]]
	row     *evaluating.Output[*Provider]
	asker   *Sensor
	counter *Sensor
}

type servedRead = stamped[llm.Served]

const providerKey = "provider:"

func (n *providerNode) Key() string { return providerKey + n.name }

func (n *providerNode) belowTheApp() placeBelowTheApp { return amongItsParts.onlyIf(n.present()) }

func isAProvider(part string) bool { return strings.HasPrefix(part, providerKey) }

func (n *providerNode) pausing() *value[pause] { return &n.paused }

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

func (n *providerNode) restore(states atomicfile.States, key string) error {
	v, err := atomicfile.Load[savedProvider](states, key)
	n.paused.Store(v.Paused)
	n.hadKeys(v.Keys)
	return err
}

func (n *providerNode) take(x Definition, why *unloaded) {
	had := n.ownSecrets()
	n.fromFileWith.take(x, why)
	n.hadKeys(had)
}

func (n *providerNode) hadKeys(keys []string) {
	if len(keys) == 0 {
		n.former.Store(nil)
		return
	}
	n.former.Store(&keys)
}

func (n *providerNode) formerKeys(hadItsFile bool) (keys []string) {
	if had := n.former.Load(); had != nil {
		keys = slices.Clone(*had)
	}
	if hadItsFile {
		now := n.keysNow()
		keys = slices.DeleteFunc(keys, func(key string) bool { return slices.Contains(now, key) })
	}
	return keys
}

type formerKeysDeleted struct{ of *providerNode }

func (c *formerKeysDeleted) apply(*graph) error {
	c.of.former.Store(nil)
	return nil
}

func (g *graph) provider(name string) *providerNode {
	n, _ := g.fromFileAt(Providers, name).(*providerNode)
	return n
}

func (g *graph) providersSetUp() iter.Seq[*providerNode] { return installed[*providerNode](g) }

func (a *App) connectionOf(name string) (to api.Connection, why *llm.Problem) {
	if name == "" {
		return to, &llm.NotChosen
	}
	n := a.graph.provider(name)
	p := &problem.Problem{What: said.T("isn't set up"), Fix: Providers.installFix(name)}
	if n != nil {
		def := n.definition.Load()
		switch {
		case def == nil:
			p = n.notLoading(false)
		case n.paused.Load() != nil:
			p = &problem.Problem{What: said.T("is disabled"), Fix: said.T(said.Cmd("providers", "enable", name))}
		default:
			return def.API, nil
		}
	}
	return to, &llm.Problem{Text: said.T("the provider "+name+" ", p.What), Fix: p.Fix}
}

func backendOver(name string, to api.Connection, env llm.Env) llm.Backend {
	if b, onThisMachine := registry.Get(name, env); onThisMachine {
		return b
	}
	return registry.OverAnAPI(name, to, env)
}

func (n *providerNode) signIns() (list []signin.SignIn) {
	if def := n.definition.Load(); def != nil {
		for _, key := range backendOver(n.name, def.API, n.g.app.LLMEnv()).Keys() {
			list = append(list, signin.With(key))
		}
	}
	return list
}

func (n *providerNode) ownSecrets() []string {
	keys := append(n.formerKeys(true), n.keysNow()...)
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

func (n *providerNode) needs() (out Dependencies) {
	if def := n.definition.Load(); def != nil {
		if app := backendOver(n.name, def.API, n.g.app.LLMEnv()).App(); app != "" {
			out.Add(appKey+app, false)
		}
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
