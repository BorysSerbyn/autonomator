package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func (a *App) Forget(name string, all bool) error {
	signIns := a.SignIns()
	if x, ok := signIns.Find(name); ok {
		return signIns.Forget(x, all)
	}
	return nil
}

func (a *App) secretEnv(owner Store, name string, secrets []programs.Secret, vars map[string]string) error {
	for _, s := range secrets {
		v, stored, err := signin.Stored(a.Plugins.Secrets, secretOf(owner, name, s))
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

func (s SignIn) Name() string { return s.name }

func (SignIn) outcome() runstatus.Outcome     { return runstatus.OutcomeNeedsReauth }
func (SignIn) untrusted(*App) (string, error) { return "", nil }
func (s SignIn) describe(a *App, r *DependencyRow) {
	v := s.view(a, dependents{})
	r.Called, r.SignIn = "sign-in", &v
}

func (s SignIn) Unmet(a *App, _ bool) *problem.Problem {
	p, ok := a.signIns.Load(s)
	if !ok {
		p, _ = a.signIns.LoadOrStore(s, a.signInProblem(s))
	}
	return p.(*problem.Problem)
}

func (a *App) signInProblem(s SignIn) *problem.Problem {
	set := a.signInSet()
	x, ok := set.Find(s.name)
	if !ok || !set.Missing(x) {
		return nil
	}
	return &problem.Problem{What: "needs the " + s.name + " sign-in", Fix: s.fix()}
}

func (a *App) signInSet() *signin.Set {
	a.signInsOnce.Do(func() { a.knownSignIns = a.SignIns() })
	return a.knownSignIns
}

func (s SignIn) fix() string { return product.Command + " auth login " + s.name }

func (s SignIn) View(a *App) SignInView { return s.view(a, a.dependents()) }

func (s SignIn) view(a *App, users dependents) SignInView {
	return SignInView{Name: s.name, SignedIn: s.Unmet(a, false) == nil, Fix: s.fix(), Dependents: users.on(s)}
}

func (a *App) SignIns() *signin.Set {
	set := a.signInsBeside()
	for _, st := range stores {
		installations, _, _ := st.load(a.Layout)
		for _, x := range installations {
			if secs := x.secrets(); len(secs) > 0 {
				s := signin.SignIn{Name: x.Name()}
				for _, sec := range secs {
					s.Secrets = append(s.Secrets, secretOf(st, x.Name(), sec))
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
				set.List = append(set.List, signin.SignIn{Name: k.Name, Elsewhere: k.Elsewhere})
			case !k.Unlisted:
				set.List = append(set.List, signin.SignIn{Name: k.Name, Optional: k.Optional, Secrets: []signin.Secret{{Key: k.Key, Label: k.Label}}})
			}
		}
	}
	for _, p := range a.Plugins.List {
		if s, ok := pluginSignIn(p); ok {
			s.Prepare, s.AccountOf = p.Prepare, a.Plugins.AccountOf(p.Name)
			set.List = append(set.List, s)
		}
	}
	return set
}

func pluginSignIn(p pluginapi.Plugin) (signin.SignIn, bool) {
	s := signin.SignIn{Name: p.Name}
	srv := p.External
	if srv == nil {
		for _, sec := range p.InProcess.Secrets {
			s.Secrets = append(s.Secrets, signin.Secret{Key: plugins.SecretKey(p.Name, sec.Name), Label: sec.Prompt})
		}
		return s, len(s.Secrets) > 0
	}
	s.OAuth, s.Pairing = config.OAuth(*srv), srv.Pairing
	if oc := srv.OAuthClient; oc != nil && s.OAuth {
		s.Secrets = append(s.Secrets, signin.Secret{Key: oc.ClientIDKey, Label: "the app's Client ID", Kept: true})
		if oc.ClientSecretKey != "" {
			s.Secrets = append(s.Secrets, signin.Secret{Key: oc.ClientSecretKey, Label: "the app's Client Secret", Kept: true})
		}
	}
	for _, k := range config.SecretKeys(*srv) {
		s.Secrets = append(s.Secrets, signin.Secret{Key: k, Label: config.AccountKeyLabel(p.Name, k)})
	}
	return s, true
}

func (a *App) secretNameFree(s Store, name string, secrets []programs.Secret) error {
	if _, taken := a.signInsBeside().Find(name); len(secrets) > 0 && taken {
		return fmt.Errorf("%s is already a sign-in's name (`%s auth login %s`): give a %s with secrets another name", name, product.Command, name, s.Noun())
	}
	return nil
}
