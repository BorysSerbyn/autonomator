package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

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

func (a *App) secretEnv(secretPrefix, name string, secrets []programs.Secret, vars map[string]string) error {
	for _, s := range secrets {
		v, stored, err := signin.Stored(a.Plugins.Secrets, secretOf(secretPrefix, name, s))
		switch {
		case err != nil:
			return fmt.Errorf("its secret %s can't be read: %w", s.Name, err)
		case !stored:
			return &mcp.NeedsReauthError{Server: name, Cause: fmt.Errorf("its secret %s isn't stored", s.Name)}
		}
		vars[s.Env] = v
	}
	return nil
}

type SignIn struct {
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

func readSignIn(_ context.Context, a *App, o *SignIn, _ bool) (Mutation, error) {
	set := a.signIns()
	x, found := set.Find(o.name)
	st := signin.State{SignedIn: true}
	if found {
		st = set.State(x)
	}
	if st.Problem != "" {
		if was := o.state.Load(); was != nil {
			st.SignedIn, st.Stored = was.state.SignedIn, was.state.Stored
		} else {
			st.SignedIn = true
		}
	}
	read := foundOn(o, &o.state, signInReading{signIn: x, found: found, state: st})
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

func (g *graph) holdSignIns(definitions) {
	for _, x := range g.app.signIns().List {
		g.hold(&SignIn{name: x.Name})
	}
}

func (g *graph) signIn(name string) *SignIn {
	s, _ := known(g, &SignIn{name: name})
	return s
}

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

func (a *App) SignIns() (*signin.Set, error) {
	list, err := answered[[]signin.SignIn](a, &signInsToStore{})
	if err != nil {
		return nil, err
	}
	c, err := a.configured()
	return &signin.Set{List: list, Plugins: a.pluginsOf(c)}, err
}

type signInsAsked struct{}

func (a *App) SignInViews() ([]SignInFacts, error) {
	return answered[[]SignInFacts](a, &signInsAsked{})
}

func (*signInsAsked) answer(_ context.Context, g *graph) (any, error) {
	set, users := g.app.signIns(), g.dependents()
	out := []SignInFacts{}
	for _, x := range set.List {
		s := g.signIn(x.Name)
		if r := s.state.Load(); r != nil && x.Listed(r.state) {
			out = append(out, s.view(users))
		}
	}
	return out, nil
}

func (a *App) signIns() *signin.Set {
	set := a.signInsBeside()
	for _, st := range stores {
		installations, _, _ := a.installed(st)
		for _, x := range installations {
			if secs := x.secrets(); len(secs) > 0 {
				s := signin.SignIn{Name: x.Name(), Kind: x.secretPrefix()}
				for _, sec := range secs {
					s.Secrets = append(s.Secrets, secretOf(x.secretPrefix(), x.Name(), sec))
				}
				set.List = append(set.List, s)
			}
		}
	}
	slices.SortStableFunc(set.List, func(x, y signin.SignIn) int { return strings.Compare(x.Name, y.Name) })
	return set
}

func (a *App) signInsBeside() *signin.Set {
	set := &signin.Set{Plugins: a.Plugins}
	for _, b := range registry.All(a.LLMEnv()) {
		for _, k := range b.Keys() {
			switch {
			case k.Elsewhere != "":
				set.List = append(set.List, signin.SignIn{Name: k.Name, Kind: k.Kind, Elsewhere: k.Elsewhere})
			case !k.Unlisted:
				set.List = append(set.List, signin.SignIn{Name: k.Name, Kind: k.Kind, Optional: k.Optional, Secrets: []signin.Secret{{Key: k.Key, Label: k.Label}}})
			}
		}
	}
	set.List = append(set.List, signin.OfPlugins(a.Plugins)...)
	return set
}

func (a *App) secretNameFree(s Store, name string, secrets []programs.Secret) error {
	if _, taken := a.signInsBeside().Find(name); len(secrets) > 0 && taken {
		return said.Errorf("%s is already a sign-in's name (`%s`): give a %s with secrets another name", name, said.Cmd("auth", "login", name), said.NounOf(s.section(a, name)))
	}
	return nil
}
