// Package signin is what `auth login` takes, signing in to each, where each
// stands, and forgetting them. The engine lists the sign-ins.
package signin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

// SignIn is one name `auth login` takes: the secrets it asks for, in order,
// then a remote server's OAuth sign-in.
type SignIn struct {
	Name string
	// Kind is what it is, as `auth status` shows it: remote or local (a
	// configured server), in-process (a plugin), api-key or token (a model
	// backend's), program, hook or watcher (their own secrets).
	Kind    string
	Secrets []Secret
	// OAuth is a remote server's browser sign-in, after Secrets.
	OAuth bool
	// Pairing is a local server's hint for approving the app.
	Pairing string
	// Prepare is what I do outside the app first (its plugin's Prepare).
	Prepare string
	// Optional is a backend's secret it works without.
	Optional bool
	// AccountOf is, for an account, the plugin it's an account of.
	AccountOf string
}

// Secret is one secret a sign-in asks for.
type Secret struct {
	Key, Label string
	// Former are keys it was stored under before Key: still read, and
	// forgotten with it.
	Former []string
	// Kept is a pre-registered OAuth app's client credential: asked for only
	// while it isn't stored, and kept on logout.
	Kept bool
}

// Set is every sign-in, sorted by name.
type Set struct {
	List []SignIn
	// Aliases are other names a sign-in is found by (a backend's former ones).
	Aliases map[string]SignIn
	// Elsewhere says, by name, how to sign in outside the app.
	Elsewhere map[string]string
	Plugins   *plugins.Set
}

// Find is the sign-in a name names, the first of several.
func (s *Set) Find(name string) (SignIn, bool) { return s.FindOf(name, "") }

// FindOf is the sign-in of a kind a name names; any kind when kind is empty.
func (s *Set) FindOf(name, kind string) (SignIn, bool) {
	if a, ok := s.Aliases[name]; ok && kind == "" {
		return a, true
	}
	i := slices.IndexFunc(s.List, func(x SignIn) bool { return x.Name == name && (kind == "" || x.Kind == kind) })
	if i < 0 {
		return SignIn{}, false
	}
	return s.List[i], true
}

// Kinds are the kinds of the sign-ins named name, in List's order.
func (s *Set) Kinds(name string) []string {
	var out []string
	for _, x := range s.List {
		if x.Name == name {
			out = append(out, x.Kind)
		}
	}
	return out
}

// Taken is whether a sign-in of another kind than kind is named name.
func (s *Set) Taken(name, kind string) bool {
	return slices.ContainsFunc(s.Kinds(name), func(k string) bool { return k != kind })
}

// Stored is the secret's value and whether it's stored, under its key or a
// former one; err is one that can't be read (a locked keychain).
func Stored(store secrets.Store, sec Secret) (value string, stored bool, err error) {
	return secrets.LookupAny(store, append([]string{sec.Key}, sec.Former...)...)
}

// State is whether a sign-in has what it needs stored.
type State struct {
	SignedIn bool
	// Problem says why it can't be told: a secret that can't be read.
	Problem string
}

// State is where a sign-in stands: its secrets and OAuth tokens stored.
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
		switch _, stored, err := Stored(s.Plugins.Secrets, sec); {
		case err != nil:
			return State{Problem: "a secret can't be read: " + err.Error()}
		case !stored:
			st.SignedIn = false
		}
	}
	return st
}

// Listed is whether `auth status` lists it: an optional one only when a
// secret is stored or can't be read.
func (s *Set) Listed(x SignIn) bool {
	return !x.Optional || slices.ContainsFunc(x.Secrets, func(sec Secret) bool {
		_, stored, err := Stored(s.Plugins.Secrets, sec)
		return stored || err != nil
	})
}

// Missing is whether something a sign-in asks for still is: a secret that
// isn't stored (one that can't be read isn't missing) or, with no secrets
// to ask for, the OAuth sign-in.
func (s *Set) Missing(x SignIn) bool {
	if len(x.Secrets) == 0 {
		in, err := s.Plugins.Client.SignedIn(x.Name)
		return x.OAuth && err == nil && !in
	}
	return slices.ContainsFunc(x.Secrets, func(sec Secret) bool {
		_, stored, err := Stored(s.Plugins.Secrets, sec)
		return err == nil && !stored
	})
}

// SignedIn is, for a server or plugin that signs in, whether it is (false
// when a secret can't be read); ok is false for one that doesn't.
func (s *Set) SignedIn(name string) (in, ok bool) {
	x, found := s.Find(name)
	if !found || (len(x.Secrets) == 0 && !x.OAuth) {
		return false, false
	}
	return s.State(x).SignedIn, true
}

// Forget forgets a sign-in's credentials (logs out): its OAuth tokens and
// its secrets, except keys another sign-in references (external servers may
// share one) and, unless all (an account's, which are its own), a
// pre-registered app's client credentials.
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

// Keys are the keys of the sign-in's secrets.
func (s *Set) Keys(name, kind string) []string {
	x, _ := s.FindOf(name, kind)
	keys := make([]string, len(x.Secrets))
	for i, sec := range x.Secrets {
		keys[i] = sec.Key
	}
	return keys
}

// Delete deletes the secrets under keys, stored or not.
func (s *Set) Delete(keys []string) error {
	for _, k := range keys {
		if err := s.Plugins.Secrets.Delete(k); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			return err
		}
	}
	return nil
}

// UI is how a sign-in reaches me: a terminal, or an MCP client. Secrets go
// from me to the keychain, never through a model.
type UI interface {
	// Prepare shows what I do outside the app first, and waits for it.
	Prepare(ctx context.Context, server, steps string) error
	// Secret asks me for one secret value.
	Secret(ctx context.Context, key, label string) (string, error)
	// SignIn sends me to an OAuth sign-in page, returning what I paste back, if anything.
	SignIn(ctx context.Context, server, url string) (string, error)
	// Say reports progress.
	Say(format string, args ...any)
}

// Login signs in: what's to do outside the app first, a local server's
// pairing, each secret, then a remote server's OAuth sign-in.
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
	// What I do outside the app first, before any credential is asked for
	// (only while something's still missing).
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
			continue // a pre-registered app's client credentials, asked for once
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
