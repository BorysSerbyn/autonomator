package signin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type SignIn struct {
	Name      string
	Kind      string
	Secrets   []Secret
	OAuth     bool
	Pairing   string
	Prepare   string
	Optional  bool
	AccountOf string
}

type Secret struct {
	Key, Label string
	Former     []string
	Kept       bool
}

type Set struct {
	List        []SignIn
	Aliases     map[string]SignIn
	Elsewhere   map[string]string
	FormerKinds map[string]string
	Plugins     *plugins.Set

	known sync.Map
}

type presence struct {
	stored bool
	err    error
}

func (s *Set) Find(name string) (SignIn, bool) { return s.FindOf(name, "") }

func (s *Set) FindOf(name, kind string) (SignIn, bool) {
	kind = cmp.Or(s.FormerKinds[kind], kind)
	if a, ok := s.Aliases[name]; ok && kind == "" {
		return a, true
	}
	i := slices.IndexFunc(s.List, func(x SignIn) bool { return x.Name == name && (kind == "" || x.Kind == kind) })
	if i < 0 {
		return SignIn{}, false
	}
	return s.List[i], true
}

func (s *Set) Kinds(name string) []string {
	var out []string
	for _, x := range s.List {
		if x.Name == name {
			out = append(out, x.Kind)
		}
	}
	return out
}

func (s *Set) Taken(name, kind string) bool {
	return slices.ContainsFunc(s.Kinds(name), func(k string) bool { return k != kind })
}

func Stored(store secrets.Store, sec Secret) (value string, stored bool, err error) {
	return secrets.LookupAny(store, append([]string{sec.Key}, sec.Former...)...)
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
	return !x.Optional || slices.ContainsFunc(x.Secrets, func(sec Secret) bool {
		stored, err := s.IsStored(sec)
		return stored || err != nil
	})
}

func (s *Set) Missing(x SignIn) bool {
	if len(x.Secrets) == 0 {
		in, err := s.Plugins.Client.SignedIn(x.Name)
		return x.OAuth && err == nil && !in
	}
	return slices.ContainsFunc(x.Secrets, func(sec Secret) bool {
		stored, err := s.IsStored(sec)
		return err == nil && !stored
	})
}

func (s *Set) SignedIn(name string) (in, ok bool) {
	x, found := s.Find(name)
	if !found || (len(x.Secrets) == 0 && !x.OAuth) {
		return false, false
	}
	return s.State(x).SignedIn, true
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
		if err := s.Delete(append([]string{sec.Key}, sec.Former...)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Set) Keys(name, kind string) []string {
	x, _ := s.FindOf(name, kind)
	keys := make([]string, len(x.Secrets))
	for i, sec := range x.Secrets {
		keys[i] = sec.Key
	}
	return keys
}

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

func (s *Set) Login(ctx context.Context, name, kind string, ui UI) error {
	if msg := s.Elsewhere[name]; msg != "" {
		return errors.New(msg)
	}
	if kinds := s.Kinds(name); kind == "" && len(kinds) > 1 {
		return fmt.Errorf("%s names more than one sign-in: say which with --kind (%s)", name, strings.Join(kinds, ", "))
	}
	x, ok := s.FindOf(name, kind)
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
	if x.Prepare != "" && s.Missing(x) {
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
