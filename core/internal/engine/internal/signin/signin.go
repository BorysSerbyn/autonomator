package signin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

type SignIn struct {
	Name      string
	Kind      string
	Elsewhere string
	Secrets   []Secret
	OAuth     bool
	Pairing   string
	Prepare   string
	Optional  bool
	AccountOf string
}

type Secret struct {
	Key, Label string
	Kept       bool
}

type Set struct {
	List    []SignIn
	Plugins *plugins.Set

	known sync.Map
}

type presence struct {
	stored bool
	err    error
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

func (s *Set) IsStored(sec Secret) (bool, error) {
	if p, ok := s.known.Load(sec.Key); ok {
		return p.(presence).stored, p.(presence).err
	}
	_, stored, err := Stored(s.Plugins.Secrets, sec)
	s.known.Store(sec.Key, presence{stored, err})
	return stored, err
}

type State struct {
	SignedIn bool
	Problem  string
}

func (s *Set) State(x SignIn) State {
	st := State{SignedIn: true}
	if x.OAuth {
		in, err := s.Plugins.Client.SignedIn(x.Name)
		if err != nil {
			return State{Problem: "its sign-in can't be read: " + err.Error()}
		}
		st.SignedIn = in
	}
	for _, sec := range x.Secrets {
		switch stored, err := s.IsStored(sec); {
		case err != nil:
			return State{Problem: "a secret can't be read: " + err.Error()}
		case !stored:
			st.SignedIn = false
		}
	}
	return st
}

func (s *Set) Listed(x SignIn) bool {
	if x.Elsewhere != "" {
		return false
	}
	return !x.Optional || slices.ContainsFunc(x.Secrets, func(sec Secret) bool {
		stored, err := s.IsStored(sec)
		return stored || err != nil
	})
}

func (s *Set) Forget(x SignIn, all bool) error {
	if x.OAuth {
		if err := s.Plugins.Client.Tokens.Forget(x.Name); err != nil {
			return err
		}
	}
	shared := map[string]bool{}
	for _, other := range s.List {
		if other.Name == x.Name {
			continue
		}
		for _, sec := range other.Secrets {
			shared[sec.Key] = true
		}
	}
	for _, sec := range x.Secrets {
		if (sec.Kept && !all) || shared[sec.Key] {
			continue
		}
		if err := s.Delete([]string{sec.Key}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Set) ReadAgain() { s.known.Clear() }

func (s *Set) Delete(keys []string) error {
	defer s.known.Clear()
	for _, k := range keys {
		if err := s.Plugins.Secrets.Delete(k); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			return err
		}
	}
	return nil
}

type UI interface {
	Prepare(ctx context.Context, server, steps string) error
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
	if x.Prepare != "" && !s.State(x).SignedIn {
		if err := ui.Prepare(ctx, x.Name, x.Prepare); err != nil {
			return err
		}
	}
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
		s.known.Clear()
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
	for _, p := range ps.List {
		if x, ok := ofPlugin(p.Plugin); ok {
			x.Prepare, x.AccountOf = p.Prepare, p.AccountOf
			out = append(out, x)
		}
	}
	return out
}

func ofPlugin(p pluginapi.Plugin) (SignIn, bool) {
	x := SignIn{Name: p.Name, Kind: "in-process"}
	srv := p.External
	if srv == nil {
		for _, sec := range p.InProcess.Secrets {
			x.Secrets = append(x.Secrets, Secret{Key: plugins.SecretKey(p.Name, sec.Name), Label: sec.Prompt})
		}
		return x, len(x.Secrets) > 0
	}
	x.Kind = "local"
	if srv.URL != "" {
		x.Kind = "remote"
	}
	x.OAuth, x.Pairing = config.OAuth(*srv), srv.Pairing
	if oc := srv.OAuthClient; oc != nil && x.OAuth {
		x.Secrets = append(x.Secrets, Secret{Key: oc.ClientIDKey, Label: "the app's Client ID", Kept: true})
		if oc.ClientSecretKey != "" {
			x.Secrets = append(x.Secrets, Secret{Key: oc.ClientSecretKey, Label: "the app's Client Secret", Kept: true})
		}
	}
	for _, k := range config.SecretKeys(*srv) {
		x.Secrets = append(x.Secrets, Secret{Key: k, Label: config.AccountKeyLabel(p.Name, k)})
	}
	return x, true
}
