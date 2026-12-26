package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (a *App) Forgetting() func(name string, all bool) error {
	signIns := a.signIns()
	return func(name string, all bool) error {
		if x, ok := signIns.Find(name); ok {
			return signIns.Forget(x, all)
		}
		return nil
	}
}

func (a *App) secretEnv(s Store, name string, secrets []programs.Secret, vars map[string]string) error {
	for _, sec := range secrets {
		v, stored, err := signin.Stored(a.Plugins.Secrets, secretOf(s, name, sec))
		switch {
		case err != nil:
			return fmt.Errorf("its secret %s can't be read: %w", sec.Name, err)
		case !stored:
			return &mcp.NeedsReauthError{Server: name, Cause: fmt.Errorf("its secret %s isn't stored", sec.Name)}
		}
		vars[sec.Env] = v
	}
	return nil
}

type SignIn struct {
	elements
	name  string
	state atomic.Pointer[signInReading]
	met
}

func (s *SignIn) Name() string           { return s.name }
func (*SignIn) Target() runstatus.Target { return runstatus.Target{Action: "show-setup"} }
func (*SignIn) Below() []statustree.Node { return nil }

func (*SignIn) called() string             { return "sign-in" }
func (*SignIn) outcome() runstatus.Outcome { return runstatus.OutcomeNeedsReauth }

const signInKey = "sign-in:"

func (s *SignIn) Key() string { return signInKey + s.Name() }
func (s *SignIn) describe(_ *App, r *DependencyFacts) {
	v := s.view(dependents{})
	r.SignIn = &v
}

type signInReading struct {
	signIn signin.SignIn
	found  bool
	state  signin.State
}

func (s *SignIn) read(_ context.Context, a *App, _ dispatch.Due) (ownChange[*SignIn], error) {
	set := a.signIns()
	x, found := set.Find(s.name)
	st := signin.State{SignedIn: true}
	if found {
		st = set.State(x)
	}
	if st.Problem != "" {
		if was := s.state.Load(); was != nil {
			st.SignedIn, st.Stored = was.state.SignedIn, was.state.Stored
		} else {
			st.SignedIn = true
		}
	}
	read := func(s *SignIn) (bool, error) {
		return holds(&s.state, signInReading{signIn: x, found: found, state: st}), nil
	}
	if st.Problem != "" {
		return read, errors.New(st.Problem)
	}
	return read, nil
}

func (s *SignIn) Verdict() statustree.Verdict {
	if r := s.state.Load(); r != nil && r.found && !r.state.SignedIn {
		return statustree.Verdict{Problems: []problem.Problem{{What: said.T(s.name + " isn't signed in"), Fix: SignInFix(s.name), Severity: problem.Error, Setup: true, Blocks: true}}}
	}
	return statustree.Verdict{}
}

func (g *graph) signIn(name string) *SignIn { return known(g, &SignIn{name: name}) }

func (s *SignIn) view(users dependents) SignInFacts {
	v := SignInFacts{Name: s.name, SignedIn: true, Fix: SignInFix(s.name), Problems: problem.Reasons(statustree.Reaching(s)), Dependents: users.on(s)}
	if r := s.state.Load(); r != nil && r.found {
		v.SignedIn, v.Unreadable, v.AccountOf, v.Kind = r.state.SignedIn, r.state.Problem, r.signIn.AccountOf, r.signIn.Kind
	}
	if !v.SignedIn {
		v.Actions.add("sign-in", "", s.name)
	}
	return v
}

func SignInFix(name string) said.Text { return said.T(said.Cmd("auth", "login", name)) }

type signInsToStore struct{}

func (*signInsToStore) answer(_ context.Context, g *graph) (any, error) {
	return g.app.signIns().List, nil
}

func (o *CommandsOwn) SignIns() (*signin.Set, error) {
	list, err := answered[[]signin.SignIn](o.Client, &signInsToStore{})
	if err != nil {
		return nil, err
	}
	readsSecrets := []statustree.Node{&backendNode{}}
	for _, x := range list {
		readsSecrets = append(readsSecrets, &SignIn{name: x.Name})
	}
	c, err := o.configured()
	return &signin.Set{List: list, Plugins: o.pluginsOf(c), Changed: func() { o.asksToCheck(readsSecrets...) }}, err
}

func (g *graph) checkUnread(ctx context.Context) error {
	var checks []*Hook
	for _, n := range all[thing](g) {
		if !statustree.Ready(n) && n.check() != nil {
			checks = append(checks, n.check())
		}
	}
	for _, x := range g.app.signIns().List {
		if s := g.signIn(x.Name); s != nil && !s.isRead(x) {
			checks = append(checks, s.checker)
		}
	}
	return g.run(ctx, checks...)
}

func (s *SignIn) isRead(x signin.SignIn) bool {
	r := s.state.Load()
	return r != nil && same(r.signIn, x)
}

type signInsAsked struct{}

func (c *Client) SignInViews() ([]SignInFacts, error) {
	return answered[[]SignInFacts](c, &signInsAsked{})
}

func (*signInsAsked) answer(_ context.Context, g *graph) (any, error) {
	set, users := g.app.signIns(), g.dependents()
	out := []SignInFacts{}
	for _, x := range set.List {
		s := g.signIn(x.Name)
		if s == nil {
			continue
		}
		if r := s.state.Load(); r != nil && x.Listed(r.state) {
			out = append(out, s.view(users))
		}
	}
	return out, nil
}

func (a *App) signIns() *signin.Set {
	set := a.signInsBeside()
	for _, o := range installed[UserDefined](a.graph) {
		x := o.defined()
		if x == nil || len(x.secrets()) == 0 {
			continue
		}
		s := signin.SignIn{Name: x.Name(), Kind: x.Store().secretPrefix()}
		for _, sec := range x.secrets() {
			s.Secrets = append(s.Secrets, secretOf(x.Store(), x.Name(), sec))
		}
		set.List = append(set.List, s)
	}
	slices.SortStableFunc(set.List, func(x, y signin.SignIn) int { return strings.Compare(x.Name, y.Name) })
	return set
}

func (a *App) signInsBeside() *signin.Set {
	return &signin.Set{Plugins: a.Plugins, List: append(a.signInsOfBackends(), signin.OfPlugins(a.Plugins)...)}
}

func (a *App) signInsOfBackends() (list []signin.SignIn) {
	for _, b := range registry.All(a.LLMEnv()) {
		for _, k := range b.Keys() {
			switch {
			case k.Elsewhere != "":
				list = append(list, signin.SignIn{Name: k.Name, Kind: k.Kind, Elsewhere: k.Elsewhere})
			case !k.Unlisted:
				list = append(list, signin.SignIn{Name: k.Name, Kind: k.Kind, Optional: k.Optional, Secrets: []signin.Secret{{Key: k.Key, Label: k.Label}}})
			}
		}
	}
	return list
}

func (a *App) secretNameFree(s Store, name string, secrets []programs.Secret) error {
	if _, taken := a.signInsBeside().Find(name); len(secrets) > 0 && taken {
		return said.Errorf("%s is already a sign-in's name (`%s`): give a %s with secrets another name", name, said.Cmd("auth", "login", name), said.NounOf(s.section()))
	}
	return nil
}

func (n *backendNode) Implies() []statustree.Node {
	var out []statustree.Node
	for _, x := range n.g.app.signInsOfBackends() {
		out = append(out, &SignIn{name: x.Name})
	}
	return out
}
