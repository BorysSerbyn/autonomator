package plugins

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
)

func Remote(s mcp.ServerSpec) bool { return s.URL != "" }

func AuthMode(s mcp.ServerSpec) string {
	switch {
	case !Remote(s):
		return ""
	case s.Auth == "":
		return mcp.AuthOAuth
	default:
		return s.Auth
	}
}

func OAuth(s mcp.ServerSpec) bool { return AuthMode(s) == mcp.AuthOAuth }

var secretRef = regexp.MustCompile(`\{([a-z0-9][a-z0-9/-]*)\}`)

func SecretKeys(s mcp.ServerSpec) []string {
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

func AccountSpec(account string, s mcp.ServerSpec) mcp.ServerSpec {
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

func StoredKeys(s mcp.ServerSpec) []string {
	keys := SecretKeys(s)
	if oc := s.OAuthClient; oc != nil && OAuth(s) {
		keys = append(keys, oc.ClientIDKey)
		if oc.ClientSecretKey != "" {
			keys = append(keys, oc.ClientSecretKey)
		}
	}
	return keys
}

func SignsIn(s mcp.ServerSpec) bool { return OAuth(s) || len(SecretKeys(s)) > 0 }

func ValidateServer(name string, s mcp.ServerSpec) error {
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
	case "", mcp.TransportStreamable, mcp.TransportSSE:
	default:
		return bad("transport must be streamable or sse")
	}
	switch AuthMode(s) {
	case mcp.AuthOAuth:
		if s.Transport == mcp.TransportSSE {
			return bad("oauth isn't supported over sse; use auth: headers or none")
		}
		if c := s.OAuthClient; c != nil && (c.ClientIDKey == "" || c.RedirectPort <= 0) {
			return bad("oauthClient needs clientIdKey and redirectPort")
		}
		return nil
	case mcp.AuthHeaders:
		if !refs {
			return bad("auth: headers needs a secret referenced in headers, e.g. Authorization: \"Bearer {my-api-key}\"")
		}
	case mcp.AuthNone:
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
