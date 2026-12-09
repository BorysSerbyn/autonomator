package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/hooks"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/signin"
	"github.com/BorysSerbyn/autonomator/core/internal/watchers"
)

// Forget forgets the credentials of the sign-in named name, if any
// (signin.Set.Forget).
func (a *App) Forget(name string, all bool) error {
	signIns := a.SignIns()
	if x, ok := signIns.Find(name); ok {
		return signIns.Forget(x, all)
	}
	return nil
}

// SignIns is every name `auth login` takes: backends' keys, servers, and the
// plugins, programs, hooks and watchers that declare secrets.
func (a *App) SignIns() *signin.Set {
	set := &signin.Set{Aliases: map[string]signin.SignIn{}, Elsewhere: map[string]string{}, Plugins: a.Plugins}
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
	own := func(kind, name string, secs []programs.Secret) {
		if len(secs) > 0 {
			s := signin.SignIn{Name: name, Kind: kind}
			for _, sec := range secs {
				s.Secrets = append(s.Secrets, programSecret(kind, name, sec))
			}
			out = append(out, s)
		}
	}
	if set, err := programs.Load(a.Layout.Programs()); err == nil {
		for _, p := range set.Programs {
			own("program", p.Name, p.Secrets)
		}
	}
	if set, err := hooks.Load(a.Layout.Hooks()); err == nil {
		for _, h := range set.Hooks {
			if h.Program != nil {
				own("hook", h.Name, h.Program.Secrets)
			}
		}
	}
	if set, err := watchers.Load(a.Layout.Watchers()); err == nil {
		for _, w := range set.Watchers {
			own("watcher", w.Name, w.Program.Secrets)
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
