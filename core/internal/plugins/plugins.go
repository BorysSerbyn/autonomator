package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/oauthex"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type Set struct {
	Listed  func() []Plugin
	Secrets secrets.Store
	Client  *mcp.Client
}

func New(store secrets.Store, lockDir string) *Set {
	return &Set{Secrets: store, Client: &mcp.Client{Name: product.Command, Version: product.Version, Tokens: tokens{store}, LockDir: lockDir}}
}

func (s *Set) Find(name string) (Plugin, bool) {
	list := s.Listed()
	i := slices.IndexFunc(list, func(p Plugin) bool { return p.Name == name })
	if i < 0 {
		return Plugin{}, false
	}
	return list[i], true
}

func (s *Set) mayRun(name string) (mcp.ServerSpec, error) {
	p, ok := s.Find(name)
	switch {
	case !ok:
		return p.Spec, fmt.Errorf("unknown plugin %q", name)
	case !p.Stopped.IsZero():
		return p.Spec, &said.Error{Text: p.Stopped}
	}
	for path, sum := range p.Files {
		if is, err := programs.Checksum(path); err != nil {
			return p.Spec, fmt.Errorf("%s: its %s can't be read: %w", name, filepath.Base(path), err)
		} else if is != sum {
			return p.Spec, said.Errorf("%s: its %s isn't the one you trusted: review it with `%s`", name, filepath.Base(path), said.Cmd("plugins", "trust", name))
		}
	}
	return p.Spec, nil
}

func (s *Set) MayRun(name string) error {
	_, err := s.mayRun(name)
	return err
}

func (s *Set) secret(server, key, name string) (string, error) {
	v, err := s.Secrets.Get(key)
	if errors.Is(err, secrets.ErrNotFound) {
		return "", &mcp.NeedsReauthError{Server: server, Cause: fmt.Errorf("secret %q not set", name)}
	}
	return v, err
}

func (s *Set) Connect(ctx context.Context, name string) (*mcp.Session, error) {
	spec, err := s.resolved(name)
	if err != nil {
		return nil, err
	}
	return s.Client.Connect(ctx, name, spec)
}

func (s *Set) resolved(name string) (mcp.ServerSpec, error) {
	spec, err := s.mayRun(name)
	if err != nil {
		return spec, err
	}
	if OAuth(spec) {
		spec.Auth = mcp.AuthOAuth
	}
	fill := func(m map[string]string) (map[string]string, error) {
		out := make(map[string]string, len(m))
		for k, v := range m {
			val, err := ExpandSecrets(v, func(key string) (string, error) { return s.secret(name, key, key) })
			if err != nil {
				return nil, err
			}
			out[k] = val
		}
		return out, nil
	}
	if spec.Env, err = fill(spec.Env); err != nil {
		return spec, err
	}
	spec.Headers, err = fill(spec.Headers)
	return spec, err
}

func (s *Set) Pair(ctx context.Context, name string) error {
	spec, err := s.mayRun(name)
	if err != nil {
		return err
	}
	if spec.URL != "" {
		return fmt.Errorf("%s is not a local server", name)
	}
	env := map[string]string{}
	for k, v := range spec.Env {
		if !strings.Contains(v, "{") {
			env[k] = v
		}
	}
	spec.Env = env
	session, err := s.Client.Connect(ctx, name, spec)
	if err != nil {
		return err
	}
	defer func() { _ = session.Close() }()
	_, err = session.ListTools(ctx, nil)
	return err
}

func (s *Set) Login(ctx context.Context, name string, signIn func(url string) (string, error)) error {
	spec, err := s.resolved(name)
	if err != nil {
		return err
	}
	var creds *oauthex.ClientCredentials
	if oc := spec.OAuthClient; oc != nil && OAuth(spec) {
		id, err := s.Secrets.Get(oc.ClientIDKey)
		if err != nil {
			return fmt.Errorf("client id (%s): %w", oc.ClientIDKey, err)
		}
		creds = &oauthex.ClientCredentials{ClientID: id}
		if oc.ClientSecretKey != "" {
			secret, err := s.Secrets.Get(oc.ClientSecretKey)
			if err != nil {
				return fmt.Errorf("client secret (%s): %w", oc.ClientSecretKey, err)
			}
			creds.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: secret}
		}
	}
	return s.Client.Login(ctx, name, spec, creds, signIn)
}

type tokens struct{ store secrets.Store }

func TokensKey(server string) string { return "oauth/" + server }

func (t tokens) Load(server string) (string, bool, error) {
	return secrets.Lookup(t.store, TokensKey(server))
}
func (t tokens) Save(server, v string) error { return t.store.Set(TokensKey(server), v) }
func (t tokens) Forget(server string) error  { return t.store.Delete(TokensKey(server)) }

const TrialTimeout = 90 * time.Second

type Trial struct {
	Tools       []mcp.Tool `json:"tools,omitempty"`
	NeedsSignIn bool       "json:\"needsSignIn,omitempty\" desc:\"NeedsSignIn means it couldn't be tried further without credentials\\n(`auth login <name>`, then `plugins check <name>`).\""
	Warnings    []string   `json:"warnings,omitempty"`
}

func (s *Set) Try(ctx context.Context, p Plugin, strict bool) (Trial, error) {
	var t Trial
	trying := *s
	trying.Listed = func() []Plugin { return []Plugin{p} }
	ctx, cancel := context.WithTimeout(ctx, TrialTimeout)
	defer cancel()
	session, err := trying.Connect(ctx, p.Name)
	if errors.Is(err, mcp.ErrNeedsReauth) {
		t.NeedsSignIn = true
		if url := p.Spec.URL; url != "" {
			if err := probeURL(ctx, url); err != nil {
				return t, fmt.Errorf("can't reach %s: %w", url, err)
			}
		}
		return t, nil
	}
	if err != nil {
		return t, fmt.Errorf("doesn't start or answer: %w", err)
	}
	defer func() { _ = session.Close() }()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		return t, fmt.Errorf("can't list its tools: %w", err)
	}
	var problems []string
	t.Tools, problems, t.Warnings = Judge(list.Tools, strict)
	if len(problems) > 0 {
		return t, errors.New(strings.Join(problems, "; "))
	}
	return t, nil
}

func Judge(list []*sdk.Tool, strict bool) (tools []mcp.Tool, problems, warnings []string) {
	var unannotated []string
	seen := map[string]bool{}
	for _, tool := range list {
		if seen[tool.Name] {
			problems = append(problems, fmt.Sprintf("tool %q is listed twice", tool.Name))
		}
		seen[tool.Name] = true
		if err := checkInputSchema(tool.InputSchema); err != nil {
			problems = append(problems, fmt.Sprintf("tool %q: %v", tool.Name, err))
		}
		pt := mcp.Tool{Name: tool.Name, ReadOnly: mcp.ToolOf(tool).ReadOnly}
		if pt.ReadOnly == nil {
			unannotated = append(unannotated, tool.Name)
		}
		tools = append(tools, pt)
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	if len(list) == 0 {
		problems = append(problems, "it offers no tools")
	}
	if len(unannotated) > 0 {
		msg := "tools without annotations: " + strings.Join(unannotated, ", ")
		if strict {
			problems = append(problems, msg+" (declare readOnlyHint on every tool: true for reads, false for writes; dry runs depend on it)")
		} else {
			warnings = append(warnings, msg+" (treated as writes: dry runs intercept them)")
		}
	}
	return tools, problems, warnings
}

func probeURL(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	return res.Body.Close()
}

func checkInputSchema(schema any) error {
	b, err := json.Marshal(schema)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		return errors.New("input schema isn't a JSON object")
	}
	if m["type"] != "object" {
		return fmt.Errorf("input schema type is %v, not object", m["type"])
	}
	return nil
}
