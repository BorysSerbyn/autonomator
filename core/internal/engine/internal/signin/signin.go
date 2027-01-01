package signin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type SignIn struct {
	Name      string
	Kind      string
	Elsewhere string
	Secrets   []Secret
	OAuth     bool
	Pairing   string
	Optional  bool
	AccountOf string
}

type Secret struct {
	Key, Label string
	Kept       bool
}

func With(k llm.Key) SignIn {
	is := SignIn{Name: k.Name, Kind: k.Kind, Optional: k.Optional, Elsewhere: k.Elsewhere}
	if k.Elsewhere == "" {
		is.Secrets = []Secret{{Key: k.Key, Label: k.Label}}
	}
	return is
}

type Set struct {
	List    []SignIn
	Plugins *plugins.Set
	Changed func(names []string)
}

func (s *Set) Find(name string) (SignIn, bool) {
	i := slices.IndexFunc(s.List, func(x SignIn) bool { return x.Name == name })
	if i < 0 {
		return SignIn{}, false
	}
	return s.List[i], true
}

func Stored(store secrets.Store, sec Secret) (value string, stored bool, err error) {
	return secrets.Lookup(store, sec.Key)
}

type State struct {
	SignedIn bool
	Problem  string
	Stored   map[string]bool
}

func (s *Set) State(x SignIn) State {
	st := State{SignedIn: true, Stored: map[string]bool{}}
	if x.OAuth {
		in, err := s.Plugins.Client.SignedIn(x.Name)
		if err != nil {
			return State{Problem: "its sign-in can't be read: " + err.Error()}
		}
		st.SignedIn = in
	}
	for _, sec := range x.Secrets {
		_, stored, err := Stored(s.Plugins.Secrets, sec)
		if err != nil {
			return State{Problem: "a secret can't be read: " + err.Error()}
		}
		st.Stored[sec.Key] = stored
		st.SignedIn = st.SignedIn && stored
	}
	return st
}

func (x SignIn) Listed(st State) bool {
	if x.Elsewhere != "" {
		return false
	}
	return !x.Optional || st.Problem != "" || slices.Contains(slices.Collect(maps.Values(st.Stored)), true)
}

func (s *Set) changed(x SignIn) {
	if s.Changed == nil {
		return
	}
	var names []string
	for _, other := range s.List {
		if other.Name == x.Name || slices.ContainsFunc(other.Secrets, func(sec Secret) bool { return x.stores(sec.Key) }) {
			names = append(names, other.Name)
		}
	}
	s.Changed(names)
}

func (x SignIn) stores(key string) bool {
	return slices.ContainsFunc(x.Secrets, func(sec Secret) bool { return sec.Key == key })
}

func (s *Set) KeysOf(x SignIn, all bool) (keys []string) {
	shared := map[string]bool{}
	for _, other := range s.List {
		if other.Name == x.Name {
			continue
		}
		for _, sec := range other.Secrets {
			shared[sec.Key] = true
		}
		shared[plugins.TokensKey(other.Name)] = other.OAuth
	}
	if x.OAuth {
		keys = append(keys, plugins.TokensKey(x.Name))
	}
	for _, sec := range x.Secrets {
		if (all || !sec.Kept) && !shared[sec.Key] {
			keys = append(keys, sec.Key)
		}
	}
	return keys
}

func (s *Set) Forget(x SignIn) error {
	defer s.changed(x)
	for _, key := range s.KeysOf(x, false) {
		if err := s.Plugins.Secrets.Delete(key); err != nil {
			return err
		}
	}
	return nil
}

type UI interface {
	Secret(ctx context.Context, key, label string) (string, error)
	SignIn(ctx context.Context, server, url string) (string, error)
	Say(format string, args ...any)
}

func (s *Set) Login(ctx context.Context, name string, ui UI) error {
	x, ok := s.Find(name)
	if x.Elsewhere != "" {
		return errors.New(x.Elsewhere)
	}
	if !ok {
		if _, plugin := s.Plugins.Find(name); plugin {
			return fmt.Errorf("%s needs no sign-in", name)
		}
		names := make([]string, len(s.List))
		for i, x := range s.List {
			names[i] = x.Name
		}
		return fmt.Errorf("unknown plugin %q (sign-in names: %s)", name, strings.Join(names, ", "))
	}
	if len(x.Secrets) == 0 && !x.OAuth {
		return fmt.Errorf("%s needs no sign-in", x.Name)
	}
	if _, plugin := s.Plugins.Find(x.Name); plugin {
		if err := s.Plugins.MayRun(x.Name); err != nil {
			return err
		}
	}
	defer s.changed(x)
	if x.Pairing != "" {
		ui.Say("Connecting to %s so it can ask you to approve "+product.Command+"…\n%s", x.Name, x.Pairing)
		if err := s.Plugins.Pair(ctx, x.Name); err != nil {
			ui.Say("(connection ended: %v)\nIf you already copied the credential, enter it next.", err)
		}
	}
	for _, sec := range x.Secrets {
		if _, stored, err := Stored(s.Plugins.Secrets, sec); sec.Kept && (stored || err != nil) {
			continue
		}
		v, err := ui.Secret(ctx, sec.Key, sec.Label)
		if err != nil {
			return err
		}
		if v = strings.TrimSpace(v); v == "" {
			return fmt.Errorf("%s is required", sec.Key)
		}
		if err := s.Plugins.Secrets.Set(sec.Key, v); err != nil {
			return err
		}
	}
	if x.OAuth {
		if err := s.Plugins.Login(ctx, x.Name, func(url string) (string, error) { return ui.SignIn(ctx, x.Name, url) }); err != nil {
			return err
		}
		ui.Say("Signed in to %s.", x.Name)
		return nil
	}
	ui.Say("Saved credentials for %s.", x.Name)
	return nil
}

func OfPlugins(ps *plugins.Set) []SignIn {
	var out []SignIn
	for _, p := range ps.Listed() {
		if p.Spec.Command != "" || p.Spec.URL != "" {
			out = append(out, OfPlugin(p))
		}
	}
	return out
}

func OfPlugin(p plugins.Plugin) SignIn {
	x := SignIn{Name: p.Name, Kind: "local", OAuth: plugins.OAuth(p.Spec), Pairing: p.Spec.Pairing, AccountOf: p.AccountOf}
	if plugins.Remote(p.Spec) {
		x.Kind = "remote"
	}
	if oc := p.Spec.OAuthClient; oc != nil && x.OAuth {
		x.Secrets = append(x.Secrets, Secret{Key: oc.ClientIDKey, Label: "the app's Client ID", Kept: true})
		if oc.ClientSecretKey != "" {
			x.Secrets = append(x.Secrets, Secret{Key: oc.ClientSecretKey, Label: "the app's Client Secret", Kept: true})
		}
	}
	for _, k := range plugins.SecretKeys(p.Spec) {
		x.Secrets = append(x.Secrets, Secret{Key: k, Label: plugins.AccountKeyLabel(p.Name, k)})
	}
	return x
}
