package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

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
	tending
	name  string
	state value[signInReading]
}

func (s *SignIn) Name() string           { return s.name }
func (*SignIn) Target() runstatus.Target { return runstatus.Target{Action: "show-setup"} }

func (*SignIn) called() string { return "sign-in" }

const signInKey = "sign-in:"

func (s *SignIn) Key() string { return signInKey + s.Name() }

type signInReading struct {
	signIn signin.SignIn
	found  bool
	state  signin.State
}

func (s *SignIn) read(_ context.Context, a *App, _ dispatch.Job) (ownChange[*SignIn], error) {
	set := a.signIns()
	x, found := set.Find(s.name)
	st := signin.State{SignedIn: true}
	if found {
		st = set.State(x)
	}
	was := s.state.Load()
	if st.Problem != "" {
		if was != nil {
			st.SignedIn, st.Stored = was.state.SignedIn, was.state.Stored
		} else {
			st.SignedIn = true
		}
	}
	read := func(s *SignIn) error {
		return s.state.holds(signInReading{signIn: x, found: found, state: st})
	}
	if st.Problem != "" {
		return read, errors.New(st.Problem)
	}
	return read, nil
}

func (s *SignIn) judged(r *signInReading, hooks hooksGo) statustree.Verdict {
	v := statustree.Verdict{Outcome: runstatus.OutcomeNeedsReauth}
	if r != nil && r.found && !r.state.SignedIn {
		v.Problems = []problem.Problem{{What: said.T(s.name + " isn't signed in"), Fix: SignInFix(s.name), Severity: problem.Error, Setup: true, Blocks: true}}
	}
	return hooks.shownIn(v)
}

func (g *graph) signIn(name string) *SignIn { return known(g, &SignIn{name: name}) }

func (s *SignIn) described(is *statustree.Status, r *signInReading) DependencyFacts {
	v := SignInFacts{Name: s.name, SignedIn: true, Fix: SignInFix(s.name), Problems: problem.Reasons(statustree.Reaching(is))}
	if r != nil && r.found {
		v.SignedIn, v.Unreadable, v.AccountOf, v.Kind = r.state.SignedIn, r.state.Problem, r.signIn.AccountOf, r.signIn.Kind
		v.stored = r.state.Stored
	}
	if !v.SignedIn {
		v.Actions.add("sign-in", "", s.name)
	}
	return DependencyFacts{SignIn: &v}
}

func (s *SignIn) view(users dependents) SignInFacts {
	v := *whatItSays(s).SignIn
	v.Dependents = users.on(s)
	return v
}

func SignInFix(name string) said.Text { return said.T(said.Cmd("auth", "login", name)) }

type signInsToStore struct{}

func (*signInsToStore) answer(_ context.Context, g *graph) (any, error) {
	return g.app.signIns().List, nil
}

func (g *graph) checkWhatsDue(ctx context.Context) error {
	var checks []Hook
	for _, n := range all[thing](g) {
		if of, says := n.(interface{ dueChecks() []Hook }); says {
			checks = append(checks, of.dueChecks()...)
		} else if !isChecked(n) && n.check() != nil {
			checks = append(checks, n.check())
		}
	}
	for _, x := range g.app.signIns().List {
		if s := g.signIn(x.Name); s != nil && !s.isRead(x) {
			checks = append(checks, s.checker)
		}
	}
	followed := g.disp.AwaitingWhatFollows(ctx, byHandNow(checks...)...)(ctx)
	return errors.Join(followed, g.disp.OnceBuilt(ctx))
}

func (s *SignIn) isRead(x signin.SignIn) bool {
	r := s.state.Load()
	return r != nil && evaluating.Same(r.signIn, x)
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
	for _, o := range installed[needsTrust](a.graph) {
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
	return &signin.Set{Plugins: a.Plugins, List: slices.Concat(a.signInsOfBackends(), a.signInsOfProviders(), signin.OfPlugins(a.Plugins))}
}

func (a *App) signInsOfBackends() (list []signin.SignIn) {
	for _, b := range registry.All(a.LLMEnv()) {
		for _, k := range b.Keys() {
			list = append(list, signin.With(k))
		}
	}
	return list
}

type signsIn interface {
	thing
	signIn() (is signin.SignIn, has bool)
}

func (a *App) signInsOfProviders() (list []signin.SignIn) {
	for _, n := range installed[signsIn](a.graph) {
		if is, has := n.signIn(); has {
			list = append(list, is)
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
