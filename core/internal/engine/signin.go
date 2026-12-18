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
	state atomic.Pointer[signInReading]
}

type signInReading struct {
	signIn signin.SignIn
	found  bool
	state  signin.State
}

func (s SignIn) object() object { return &signInObject{def: s} }

func (o *signInObject) Name() string             { return o.def.name }
func (o *signInObject) Target() runstatus.Target { return o.def.Target() }
func (o *signInObject) Key() string              { return objectKey(o.def) }
func (o *signInObject) Below() []Node            { return nil }
func (o *signInObject) definition() Dependency   { return o.def }

func (o *signInObject) gather(ctx context.Context, a *App) error {
	if o.state.Load() != nil {
		return nil
	}
	return readSignIn(ctx, a, o)
}

func readSignIn(_ context.Context, a *App, n Node) error {
	o := n.(*signInObject)
	set := a.SignIns()
	x, found := set.Find(o.def.name)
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
	o.state.Store(&signInReading{signIn: x, found: found, state: st})
	if st.Problem != "" {
		return errors.New(st.Problem)
	}
	return nil
}

func (g *graph) readSignIns(ctx context.Context) {
	for _, n := range g.of(SignIn{}.called()) {
		_ = readSignIn(ctx, g.current(), n)
	}
}

func (o *signInObject) Problems() []problem.Problem {
	if r := o.state.Load(); r != nil && r.found && !r.state.SignedIn {
		return []problem.Problem{{What: said.T(o.def.name + " isn't signed in"), Fix: SignInFix(o.def.name), Severity: problem.Error, Setup: true, Blocks: true}}
	}
	return nil
}

func (g *graph) signIn(name string) *signInReading {
	g.mu.Lock()
	o, _ := g.kept[objectKey(SignIn{name})].(*signInObject)
	g.mu.Unlock()
	if o == nil {
		return nil
	}
	return o.state.Load()
}

func everySignIn(a *App) Dependencies {
	var ds Dependencies
	for _, x := range a.SignIns().List {
		ds.Add(SignIn{x.Name}, false)
	}
	return ds
}

func (s SignIn) view(a *App, users dependents) SignInFacts {
	v := SignInFacts{Name: s.name, SignedIn: true, Fix: SignInFix(s.name), Dependents: users.on(s)}
	if r := a.held().signIn(s.name); r != nil && r.found {
		v.SignedIn, v.Problem, v.AccountOf, v.Kind = r.state.SignedIn && r.state.Problem == "", r.state.Problem, r.signIn.AccountOf, r.signIn.Kind
	}
	if !v.SignedIn {
		v.Actions.add("sign-in", "", s.name)
	}
	return v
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
		if r := g.signIn(x.Name); r != nil && x.Listed(r.state) {
			out = append(out, SignIn{x.Name}.view(a, users))
		}
	}
	return out, users.err
}

func (a *App) SignIns() *signin.Set {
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
