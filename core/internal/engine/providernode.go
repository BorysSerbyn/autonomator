package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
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
	return said.T("add it: `", said.Cmd("providers", "add", name, "<url>"), "`, or choose another backend: `", said.Cmd("settings", "set", settings.BackendSetting, "<backend>"), "`")
}

func (s *providerStore) inUse(g *graph, name string) error {
	if g.app.Settings().String(settings.BackendSetting) == name {
		return said.Errorf("%s is what your prompts run on: choose another backend first (`%s`)", name, said.Cmd("setup", "--backend"))
	}
	return nil
}

type providerNode struct {
	fromFileWith[providerDefinition, *providerDefinition]
}

const providerKey = "provider:"

func (n *providerNode) Key() string { return providerKey + n.name }

func (g *graph) provider(name string) *providerNode {
	n, _ := g.fromFileAt(Providers, name).(*providerNode)
	return n
}

func (n *providerNode) connection() (to api.Connection, loads bool) {
	if n != nil {
		if def := n.definition.Load(); def != nil {
			return def.API, true
		}
	}
	return to, false
}

func (a *App) connectionOf(name string) (to api.Connection, why *llm.Problem) {
	n := a.graph.provider(name)
	if to, loads := n.connection(); loads {
		return to, nil
	}
	p := &problem.Problem{What: said.T("isn't set up"), Fix: Providers.installFix(name)}
	if n != nil {
		p = n.notLoading(false)
	}
	return to, &llm.Problem{Text: said.T("the provider "+name+" ", p.What), Fix: p.Fix}
}

func (n *providerNode) signIn() (is signin.SignIn, has bool) {
	to, loads := n.connection()
	if !loads {
		return is, false
	}
	return signin.With(to.Key(n.name)), true
}

func (n *providerNode) ownSecrets() (keys []string) {
	if is, has := n.signIn(); has {
		for _, sec := range is.Secrets {
			keys = append(keys, sec.Key)
		}
	}
	return keys
}

func (n *providerNode) Implies() (says desired.Says) {
	if is, has := n.signIn(); has {
		says.Implies = append(says.Implies, signInKey+is.Name)
	}
	return says
}

func (n *providerNode) judged(why *unloaded, taken *fileTaken, hooks hooksGo) statustree.Verdict {
	v := statustree.Verdict{NotTakenIn: taken == nil}
	if p := n.notLoadingAs(why, true); p != nil && taken != nil {
		p.What = said.T("the provider "+n.name+" ", p.What)
		v.Problems = []problem.Problem{*p}
	}
	return hooks.shownIn(v)
}
