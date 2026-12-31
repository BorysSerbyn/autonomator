package engine

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func programSecretsByName(a *App, s secrets.Store) error {
	if err := a.Layout.sees(Hooks); err != nil {
		return err
	}
	if s == nil {
		return nil
	}
	l := a.Layout
	var left []error
	for _, name := range l.everNamed() {
		for _, secret := range l.secretsDeclaredBy(name) {
			from, to := SecretKey("hook", name, secret), SecretKey(Hooks.secretPrefix(), name, secret)
			if err := oneSecret(s, from, to, l.formerSection(name) == formerHooks); err != nil {
				left = append(left, leftAsIs(fmt.Errorf("the secret %s of %s: %w", secret, name, err)))
			}
		}
	}
	return errors.Join(left...)
}

func (l Layout) everNamed() []string {
	out, _ := Hooks.names(l)
	for _, path := range glob(filepath.Dir(l.StateOf(Hooks.key(""))), "*.json") {
		out = append(out, strings.TrimSuffix(filepath.Base(path), ".json"))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (l Layout) secretsDeclaredBy(name string) []string {
	d, err := l.parsed(name)
	if err != nil {
		if rec := l.trustedAs(name); rec != nil {
			return rec.Secrets()
		}
		return nil
	}
	var out []string
	for _, sec := range secretsOf(d) {
		out = append(out, sec.Name)
	}
	return out
}

func oneSecret(s secrets.Store, from, to string, fromIsUsed bool) error {
	if !fromIsUsed {
		if _, stored, err := secrets.Lookup(s, to); err != nil {
			return err
		} else if stored {
			return s.Delete(from)
		}
	}
	return replaceSecret(s, from, to)
}

func replaceSecret(s secrets.Store, from, to string) error {
	v, stored, err := secrets.Lookup(s, from)
	if err != nil || !stored {
		return err
	}
	if err := s.Set(to, v); err != nil {
		return err
	}
	if now, _, err := secrets.Lookup(s, to); err != nil || now != v {
		return errors.Join(fmt.Errorf("%s isn't kept as %s", from, to), err)
	}
	return s.Delete(from)
}
