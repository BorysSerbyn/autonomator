package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/names"

	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func Remote(s pluginapi.ServerSpec) bool { return s.URL != "" }

func AuthMode(s pluginapi.ServerSpec) string {
	switch {
	case !Remote(s):
		return ""
	case s.Auth == "":
		return pluginapi.AuthOAuth
	default:
		return s.Auth
	}
}

func OAuth(s pluginapi.ServerSpec) bool { return AuthMode(s) == pluginapi.AuthOAuth }

var secretRef = regexp.MustCompile(`\{([a-z0-9][a-z0-9/-]*)\}`)

func SecretKeys(s pluginapi.ServerSpec) []string {
	seen := map[string]bool{}
	var keys []string
	for _, m := range []map[string]string{s.Env, s.Headers} {
		names := make([]string, 0, len(m))
		for k := range m {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			for _, ref := range secretRef.FindAllStringSubmatch(m[k], -1) {
				if !seen[ref[1]] {
					seen[ref[1]] = true
					keys = append(keys, ref[1])
				}
			}
		}
	}
	return keys
}

func ExpandSecrets(v string, get func(key string) (string, error)) (string, error) {
	var firstErr error
	out := secretRef.ReplaceAllStringFunc(v, func(ref string) string {
		val, err := get(ref[1 : len(ref)-1])
		if err != nil && firstErr == nil {
			firstErr = err
		}
		return val
	})
	return out, firstErr
}

func AccountSecretKey(account, key string) string { return "account/" + account + "/" + key }

func AccountKeyLabel(account, key string) string {
	return strings.TrimPrefix(key, "account/"+account+"/")
}

func AccountSpec(account string, s pluginapi.ServerSpec) pluginapi.ServerSpec {
	own := func(m map[string]string) map[string]string {
		if m == nil {
			return nil
		}
		out := make(map[string]string, len(m))
		for k, v := range m {
			out[k] = secretRef.ReplaceAllStringFunc(v, func(ref string) string {
				return "{" + AccountSecretKey(account, ref[1:len(ref)-1]) + "}"
			})
		}
		return out
	}
	s.Env, s.Headers = own(s.Env), own(s.Headers)
	s.Args, s.Scopes = slices.Clone(s.Args), slices.Clone(s.Scopes)
	if oc := s.OAuthClient; oc != nil {
		c := *oc
		c.ClientIDKey = AccountSecretKey(account, c.ClientIDKey)
		if c.ClientSecretKey != "" {
			c.ClientSecretKey = AccountSecretKey(account, c.ClientSecretKey)
		}
		s.OAuthClient = &c
	}
	return s
}

func SignsIn(s pluginapi.ServerSpec) bool { return OAuth(s) || len(SecretKeys(s)) > 0 }

func ValidateServer(name string, s pluginapi.ServerSpec) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("server %q: "+format, append([]any{name}, args...)...)
	}
	if (s.Command == "") == (s.URL == "") {
		return bad("set exactly one of command or url")
	}
	refs := len(SecretKeys(s)) > 0
	if !Remote(s) {
		if s.Transport != "" || s.Auth != "" || len(s.Headers) > 0 || len(s.Scopes) > 0 || s.OAuthClient != nil {
			return bad("transport, auth, headers, scopes and oauthClient are for url servers")
		}
		if s.Pairing != "" && !refs {
			return bad("pairing needs a secret referenced in env")
		}
		return nil
	}
	if len(s.Args) > 0 || len(s.Env) > 0 || s.Pairing != "" || s.Dir != "" {
		return bad("args, env, dir and pairing are for command servers")
	}
	switch s.Transport {
	case "", pluginapi.TransportStreamable, pluginapi.TransportSSE:
	default:
		return bad("transport must be streamable or sse")
	}
	switch AuthMode(s) {
	case pluginapi.AuthOAuth:
		if s.Transport == pluginapi.TransportSSE {
			return bad("oauth isn't supported over sse; use auth: headers or none")
		}
		if c := s.OAuthClient; c != nil && (c.ClientIDKey == "" || c.RedirectPort <= 0) {
			return bad("oauthClient needs clientIdKey and redirectPort")
		}
		return nil
	case pluginapi.AuthHeaders:
		if !refs {
			return bad("auth: headers needs a secret referenced in headers, e.g. Authorization: \"Bearer {my-api-key}\"")
		}
	case pluginapi.AuthNone:
		if refs {
			return bad("auth: none can't reference secrets; use auth: headers")
		}
	default:
		return bad("auth must be oauth, headers or none")
	}
	if len(s.Scopes) > 0 || s.OAuthClient != nil {
		return bad("scopes and oauthClient are for auth: oauth")
	}
	return nil
}

func ValidatePlugins(ps []pluginapi.Plugin) error {
	seen := map[string]bool{}
	var errs []error
	for _, p := range ps {
		if err := validatePlugin(p); err != nil {
			errs = append(errs, err)
		}
		if seen[p.Name] {
			errs = append(errs, fmt.Errorf("plugin %q registered twice", p.Name))
		}
		seen[p.Name] = true
	}
	return errors.Join(errs...)
}

func validatePlugin(p pluginapi.Plugin) error {
	if !names.Valid(p.Name) {
		return fmt.Errorf("plugin %q: names are lowercase letters, digits and dashes", p.Name)
	}
	for i, d := range p.Dependencies {
		named := d.App + d.Permission + d.Server
		switch {
		case named != d.App && named != d.Permission && named != d.Server || named == "":
			return fmt.Errorf("plugin %q: a dependency is an app, a permission or another plugin (pluginapi.App, pluginapi.Permission, pluginapi.Server)", p.Name)
		case d.TurnedOff && d.App == "":
			return fmt.Errorf("plugin %q: %s: only an app can be turned off", p.Name, named)
		case d.App != "" && !names.Valid(d.App):
			return fmt.Errorf("plugin %q: app %q: an app's name is lowercase letters, digits and dashes", p.Name, d.App)
		case d.Server == p.Name:
			return fmt.Errorf("plugin %q: it can't depend on itself", p.Name)
		case slices.ContainsFunc(p.Dependencies[:i], func(o pluginapi.Dependency) bool {
			return o.App == d.App && o.Permission == d.Permission && o.Server == d.Server
		}):
			return fmt.Errorf("plugin %q: %s twice", p.Name, named)
		}
		if d.Permission != "" {
			if _, err := permissions.Check(fmt.Sprintf("plugin %q", p.Name), []string{d.Permission}); err != nil {
				return err
			}
		}
	}
	switch {
	case (p.External == nil) == (p.InProcess == nil):
		return fmt.Errorf("plugin %q: set exactly one of External or InProcess", p.Name)
	case p.External != nil:
		return ValidateServer(p.Name, *p.External)
	case p.InProcess.Serve == nil:
		return fmt.Errorf("plugin %q: InProcess needs Serve", p.Name)
	}
	for _, s := range p.InProcess.Secrets {
		if !names.Valid(s.Name) {
			return fmt.Errorf("plugin %q: secret %q: names are lowercase letters, digits and dashes", p.Name, s.Name)
		}
	}
	return nil
}
