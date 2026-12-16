package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (a *App) Forget(name string, all bool) error {
	signIns := a.SignIns()
	if x, ok := signIns.Find(name); ok {
		return signIns.Forget(x, all)
	}
	return nil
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

type SignIn struct{ name string }

func (s SignIn) Name() string           { return s.name }
func (SignIn) Target() runstatus.Target { return runstatus.Target{Action: "show-setup"} }

func (SignIn) outcome() runstatus.Outcome { return runstatus.OutcomeNeedsReauth }
func (SignIn) untrusted(*App) said.Text   { return said.Text{} }
func (SignIn) called() string             { return "sign-in" }
func (s SignIn) describe(a *App, r *DependencyFacts) {
	v := s.view(a, dependents{})
	r.SignIn = &v
}

type signInObject struct {
	def   SignIn
	state atomic.Pointer[signInState]
}

type signInState struct{ found, signedIn bool }

func (s SignIn) object() object { return &signInObject{def: s} }

func (o *signInObject) Name() string             { return o.def.name }
func (o *signInObject) Target() runstatus.Target { return o.def.Target() }
func (o *signInObject) Below() []Node            { return nil }
func (o *signInObject) definition() Dependency   { return o.def }

func (o *signInObject) gather(_ context.Context, a *App) error {
	_, st, ok := a.signInState(o.def.name)
	if st.Problem != "" {
		return errors.New(st.Problem)
	}
	o.state.Store(&signInState{ok, st.SignedIn})
	return nil
}

func (o *signInObject) Problems() []problem.Problem {
	if s := o.state.Load(); s != nil && s.found && !s.signedIn {
		return []problem.Problem{{What: said.T(o.def.name + " isn't signed in"), Fix: SignInFix(o.def.name), Severity: problem.Error, Setup: true, Blocks: true}}
	}
	return nil
}

func (a *App) signInSet() *signin.Set {
	a.passMu.Lock()
	defer a.passMu.Unlock()
	if a.knownSignIns == nil {
		set := a.SignIns()
		var wg sync.WaitGroup
		for _, x := range set.List {
			wg.Go(func() { a.signIns.LoadOrStore(x.Name, set.State(x)) })
		}
		wg.Wait()
		a.knownSignIns = set
	}
	return a.knownSignIns
}

func (s SignIn) view(a *App, users dependents) SignInFacts {
	v := SignInFacts{Name: s.name, SignedIn: true, Fix: SignInFix(s.name), Dependents: users.on(s)}
	if x, st, ok := a.signInState(s.name); ok {
		v.SignedIn, v.Problem, v.AccountOf, v.Kind = st.SignedIn, st.Problem, x.AccountOf, x.Kind
	}
	if !v.SignedIn {
		v.Actions.add("sign-in", "", s.name)
	}
	return v
}

func (a *App) signInState(name string) (signin.SignIn, signin.State, bool) {
	set := a.signInSet()
	x, ok := set.Find(name)
	if !ok {
		return x, signin.State{}, false
	}
	st, ok := a.signIns.Load(name)
	if !ok {
		st, _ = a.signIns.LoadOrStore(name, set.State(x))
	}
	return x, st.(signin.State), true
}

func SignInFix(name string) said.Text { return said.T(said.Cmd("auth", "login", name)) }

type signInsAsked struct{}

func (a *App) SignInViews() ([]SignInFacts, error) {
	return answered[[]SignInFacts](a, &signInsAsked{})
}

func (*signInsAsked) answer(_ context.Context, g *graph) (any, error) {
	a := g.current()
	set, users := a.SignIns(), a.dependents()
	out := []SignInFacts{}
	for _, x := range set.List {
		if set.Listed(x) {
			out = append(out, SignIn{x.Name}.view(a, users))
		}
	}
	return out, users.err
}

func (a *App) SignIns() *signin.Set {
	set := a.signInsBeside()
	for _, st := range stores {
		installations, _, _ := st.load(a.Layout)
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
