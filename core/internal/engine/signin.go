package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/former"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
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

func (a *App) secretEnv(kind, name string, secrets []programs.Secret, vars map[string]string) error {
	for _, s := range secrets {
		v, stored, err := signin.Stored(a.Plugins.Secrets, installationSecret(kind, name, s))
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

type SignIn struct{ name, kind string }

func programDependencies(p programs.Program) []Dependency {
	deps := append(permissionsOf(p.Permissions), appDependencies(p.Needs, p.Holds)...)
	if len(p.Secrets) > 0 {
		deps = append(deps, SignIn{p.Name, p.Kind})
	}
	return deps
}

func signInsOf(a *App, x Dependent) []SignIn {
	var out []SignIn
	for _, d := range x.Dependencies(a) {
		inner, _ := unwrap(d)
		if s, ok := inner.(SignIn); ok {
			out = append(out, s)
		}
	}
	return out
}

func (s SignIn) Name() string     { return "the " + s.name + " sign-in" }
func (SignIn) NeedsConsent() bool { return false }

func (s SignIn) Unmet(a *App) *problem.Problem {
	p, ok := a.signIns.Load(s)
	if !ok {
		p, _ = a.signIns.LoadOrStore(s, a.signInProblem(s))
	}
	return p.(*problem.Problem)
}

func (a *App) signInProblem(s SignIn) *problem.Problem {
	set := a.SignIns()
	x, ok := set.FindOf(s.name, s.kind)
	if !ok {
		return nil
	}
	for _, sec := range x.Secrets {
		if _, _, err := signin.Stored(a.Plugins.Secrets, sec); err != nil {
			return &problem.Problem{Text: fmt.Sprintf("has a secret that can't be read: %v", err), Outcome: runstatus.OutcomeFailed}
		}
	}
	if !set.Missing(x) {
		return nil
	}
	return &problem.Problem{Text: "needs " + s.Name(), Fix: a.signInCommand(SignInNeed{x.Name, x.Kind}), Outcome: runstatus.OutcomeNeedsReauth}
}

func (a *App) signInCommand(n SignInNeed) string {
	if len(a.SignIns().Kinds(n.Name)) > 1 {
		return product.Command + " auth login " + n.Name + " --kind " + n.Kind
	}
	return product.Command + " auth login " + n.Name
}

type SignInNeed struct {
	Name string `json:"name"`
	Kind string `json:"kind" jsonschema:"enum=remote,enum=local,enum=in-process,enum=api-key,enum=token,enum=program,enum=hook,enum=stream"`
}

func (a *App) SignInsNeeded(x Dependent) []SignInNeed {
	var out []SignInNeed
	signIns := a.SignIns()
	for _, w := range signInsOf(a, x) {
		if s, ok := signIns.FindOf(w.name, w.kind); ok && w.Unmet(a) != nil && !slices.Contains(out, SignInNeed{s.Name, s.Kind}) {
			out = append(out, SignInNeed{s.Name, s.Kind})
		}
	}
	return out
}

func (a *App) SignIns() *signin.Set {
	set := &signin.Set{Aliases: map[string]signin.SignIn{}, Elsewhere: map[string]string{}, FormerKinds: former.Kinds(), Plugins: a.Plugins}
	var out []signin.SignIn
	for _, b := range registry.All(a.LLMEnv()) {
		for _, k := range b.Keys() {
			s := signin.SignIn{Name: k.Name, Kind: k.Kind, Optional: k.Optional, Secrets: []signin.Secret{{Key: k.Key, Label: k.Label, Former: k.Former}}}
			for _, alias := range k.Aliases {
				set.Aliases[alias] = s
			}
			if k.Elsewhere != "" {
				set.Elsewhere[k.Name] = k.Elsewhere
			}
			if !k.Unlisted {
				out = append(out, s)
			}
		}
	}
	for name, srv := range a.Config.MCPServers {
		s := signin.SignIn{Name: name, Kind: "local", OAuth: config.OAuth(srv), Pairing: srv.Pairing}
		if config.Remote(srv) {
			s.Kind = "remote"
		}
		if oc := srv.OAuthClient; oc != nil && s.OAuth {
			s.Secrets = append(s.Secrets, signin.Secret{Key: oc.ClientIDKey, Label: "the app's Client ID", Kept: true})
			if oc.ClientSecretKey != "" {
				s.Secrets = append(s.Secrets, signin.Secret{Key: oc.ClientSecretKey, Label: "the app's Client Secret", Kept: true})
			}
		}
		for _, k := range config.SecretKeys(srv) {
			s.Secrets = append(s.Secrets, signin.Secret{Key: k, Label: config.AccountKeyLabel(name, k)})
		}
		out = append(out, s)
	}
	for _, p := range a.Plugins.List {
		if p.InProcess == nil || len(p.InProcess.Secrets) == 0 {
			continue
		}
		s := signin.SignIn{Name: p.Name, Kind: "in-process"}
		for _, sec := range p.InProcess.Secrets {
			s.Secrets = append(s.Secrets, signin.Secret{Key: plugins.SecretKey(p.Name, sec.Name), Label: sec.Prompt})
		}
		out = append(out, s)
	}
	for _, st := range stores {
		installations, _, _ := st.load(a.Layout)
		for _, x := range installations {
			if secs := x.secrets(); len(secs) > 0 {
				s := signin.SignIn{Name: x.Name(), Kind: st.Noun}
				for _, sec := range secs {
					s.Secrets = append(s.Secrets, installationSecret(st.Noun, x.Name(), sec))
				}
				out = append(out, s)
			}
		}
	}
	for i := range out {
		if p, ok := a.Plugins.Find(out[i].Name); ok {
			out[i].Prepare = p.Prepare
		}
		out[i].AccountOf = a.Plugins.Accounts[out[i].Name]
	}
	slices.SortStableFunc(out, func(x, y signin.SignIn) int { return strings.Compare(x.Name, y.Name) })
	set.List = out
	return set
}

func (a *App) secretNameFree(name, noun string, secrets []programs.Secret) error {
	if len(secrets) > 0 && a.SignIns().Taken(name, noun) {
		return fmt.Errorf("%s is already a sign-in's name (`%s auth login %s`): give a %s with secrets another name", name, product.Command, name, noun)
	}
	return nil
}
