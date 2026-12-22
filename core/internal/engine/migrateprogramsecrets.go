package engine

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func programSecretsByName(a *App, s secrets.Store) error {
	if s == nil {
		return nil
	}
	l := a.Layout
	var left []error
	for name, declared := range l.secretsOfHooks() {
		for _, secret := range declared {
			if err := replaceSecret(s, SecretKey("hook", name, secret), SecretKey(Hooks.secretPrefix(), name, secret)); err != nil {
				left = append(left, leftAsIs(fmt.Errorf("the secret %s of %s: %w", secret, name, err)))
			}
		}
	}
	return errors.Join(left...)
}

func (l Layout) secretsOfHooks() map[string][]string {
	out := map[string][]string{}
	installed, _ := Hooks.names(l)
	for _, path := range glob(filepath.Dir(l.StateOf(Hooks.key(""))), "*.json") {
		installed = append(installed, strings.TrimSuffix(filepath.Base(path), ".json"))
	}
	for _, name := range installed {
		if l.sectionOf(name) != formerHooks {
			continue
		}
		var declared []string
		if d, err := l.parsed(name); err == nil {
			for _, sec := range secretsOf(d) {
				declared = append(declared, sec.Name)
			}
		} else if rec := l.trustedAs(name); rec != nil && rec.Program != nil {
			declared = rec.Program.Secrets
		}
		out[name] = declared
	}
	return out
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
