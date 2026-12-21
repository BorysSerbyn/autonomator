package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type Plugin struct {
	Name        string
	AccountOf   string
	Spec        mcp.ServerSpec
	Permissions []string
}

type Set struct {
	Listed  func() []Plugin
	Secrets secrets.Store
	Client  *mcp.Client
	Config  string
	Dir     string
	Writes  func(write func() error) error
}

func (s *Set) write(w func() error) error {
	if s.Writes == nil {
		return w()
	}
	return s.Writes(w)
}

func New(store secrets.Store, path, dir, lockDir string) *Set {
	return &Set{Secrets: store, Config: path, Dir: dir,
		Client: &mcp.Client{Name: product.Command, Version: product.Version, Tokens: tokens{store}, LockDir: lockDir}}
}

func ListOf(cfg config.Config) ([]Plugin, error) {
	var list []Plugin
	for _, name := range slices.Sorted(maps.Keys(cfg.MCPServers)) {
		srv := cfg.MCPServers[name]
		list = append(list, Plugin{Name: name, Spec: srv.ServerSpec, Permissions: srv.Permissions})
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(cfg.Accounts)) {
		of := cfg.Accounts[name]
		bad := func(format string, args ...any) {
			errs = append(errs, fmt.Errorf("config accounts.%s: "+format, append([]any{name}, args...)...))
		}
		i := slices.IndexFunc(list, func(p Plugin) bool { return p.Name == of })
		switch {
		case cfg.Accounts[of] != "":
			bad("%s is an account itself (of %s); make it an account of %s", of, cfg.Accounts[of], cfg.Accounts[of])
		case i < 0:
			bad("no plugin %q", of)
		default:
			acct := list[i]
			acct.Name, acct.AccountOf, acct.Spec = name, of, config.AccountSpec(name, acct.Spec)
			list = append(list, acct)
		}
	}
	return list, errors.Join(errs...)
}

func (s *Set) Find(name string) (Plugin, bool) {
	list := s.Listed()
	i := slices.IndexFunc(list, func(p Plugin) bool { return p.Name == name })
	if i < 0 {
		return Plugin{}, false
	}
	return list[i], true
}

func (s *Set) server(name string) (mcp.ServerSpec, bool) {
	p, ok := s.Find(name)
	return p.Spec, ok
}

func (s *Set) accountOf(name string) (string, bool) {
	p, ok := s.Find(name)
	return p.AccountOf, ok && p.AccountOf != ""
}

func (s *Set) AccountsOf(name string) []string {
	var out []string
	for _, p := range s.Listed() {
		if p.AccountOf == name {
			out = append(out, p.Name)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Set) AddAccount(name, of string) error {
	if !names.Valid(name) {
		return fmt.Errorf("%q can't name an account: lowercase letters, digits and dashes", name)
	}
	if base, ok := s.accountOf(name); ok {
		return fmt.Errorf("%s is already an account of %s", name, base)
	}
	if _, ok := s.Find(name); ok {
		return fmt.Errorf("%q is already a plugin; choose another name", name)
	}
	if base, ok := s.accountOf(of); ok {
		return fmt.Errorf("%s is itself an account of %s: add an account of %s", of, base, base)
	}
	p, ok := s.Find(of)
	switch {
	case !ok:
		return fmt.Errorf("no plugin %q", of)
	case !config.SignsIn(p.Spec):
		return fmt.Errorf("%s has no credentials of its own: an account of it would be the same server again", of)
	}
	return s.write(func() error { return config.SetAccount(s.Config, name, of) })
}

func (s *Set) Add(ctx context.Context, name string, spec mcp.ServerSpec, perms []string, staging string, replace bool, trying func()) (server config.Server, trial Trial, err error) {
	if of, ok := s.accountOf(name); ok {
		return server, trial, fmt.Errorf("%q is an account of %s; choose another name", name, of)
	}
	if !names.Valid(name) {
		return server, trial, notAName(name)
	}
	prev, exists := s.server(name)
	if exists && !replace {
		return server, trial, fmt.Errorf("%q already exists; use --replace to replace it", name)
	}
	if c := spec.Command; c != "" && strings.ContainsAny(c, PathSeparators) && !filepath.IsAbs(c) {
		return server, trial, fmt.Errorf("--command %q: use an absolute path (it runs from the daemon, not from here)", c)
	}
	trying()
	if server.Permissions, err = permissions.Check("--permission", perms); err != nil {
		return server, trial, err
	}
	if staging != "" {
		if spec.URL != "" || spec.Command != "" || len(spec.Args)+len(spec.Env)+len(spec.Headers)+len(perms) > 0 {
			return server, trial, errors.New("--dir takes everything from the folder's plugin.yaml; don't combine it with --url, --command, --arg, --env, --header or --permission")
		}
		if server, trial, err = s.install(ctx, name, staging); err != nil {
			return server, trial, err
		}
		defer func() { _ = os.RemoveAll(staging) }()
	} else {
		if err := config.ValidateServer(name, spec); err != nil {
			return server, trial, err
		}
		if trial, err = s.Try(ctx, name, &spec, false); err != nil {
			return server, trial, fmt.Errorf("trial failed, nothing added: %w", err)
		}
		server.ServerSpec = spec
	}
	return server, trial, s.write(func() error {
		finish := func(bool) {}
		if staging != "" {
			var err error
			if finish, err = placeFolder(staging, filepath.Join(s.Dir, name)); err != nil {
				return err
			}
		}
		if err := config.SetServer(s.Config, name, server); err != nil {
			finish(false)
			return err
		}
		finish(true)
		if exists && s.Managed(prev) && filepath.Clean(prev.Dir) != filepath.Clean(server.Dir) {
			_ = os.RemoveAll(prev.Dir)
		}
		return nil
	})
}

func (s *Set) Remove(name string, forget func(name string, all bool) error) (accountOf string, err error) {
	if of, ok := s.accountOf(name); ok {
		if err := s.write(func() error { _, err := config.RemoveAccount(s.Config, name); return err }); err != nil {
			return "", err
		}
		if err := forget(name, true); err != nil {
			return "", errors.Join(fmt.Errorf("removed %s, but couldn't forget its credentials", name), err)
		}
		return of, nil
	}
	if accts := s.AccountsOf(name); len(accts) > 0 {
		return "", fmt.Errorf("%s has accounts (%s): remove them first", name, strings.Join(accts, ", "))
	}
	spec, _ := s.server(name)
	removed := false
	if err := s.write(func() error {
		var err error
		if removed, err = config.RemoveServer(s.Config, name); err != nil || !removed || !s.Managed(spec) {
			return err
		}
		if err := os.RemoveAll(spec.Dir); err != nil {
			return fmt.Errorf("removed %s, but not its folder: %w", name, err)
		}
		return nil
	}); err != nil {
		return "", err
	}
	if !removed {
		return "", fmt.Errorf("no plugin %q in config", name)
	}
	if err := forget(name, false); err != nil {
		return "", fmt.Errorf("removed %s, but couldn't forget its credentials: %w", name, err)
	}
	return "", nil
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
	spec, ok := s.server(name)
	if !ok {
		return spec, fmt.Errorf("unknown plugin %q", name)
	}
	if config.OAuth(spec) {
		spec.Auth = mcp.AuthOAuth
	}
	fill := func(m map[string]string) (map[string]string, error) {
		out := make(map[string]string, len(m))
		for k, v := range m {
			val, err := config.ExpandSecrets(v, func(key string) (string, error) { return s.secret(name, key, key) })
			if err != nil {
				return nil, err
			}
			out[k] = val
		}
		return out, nil
	}
	var err error
	if spec.Env, err = fill(spec.Env); err != nil {
		return spec, err
	}
	spec.Headers, err = fill(spec.Headers)
	return spec, err
}

func (s *Set) Pair(ctx context.Context, name string) error {
	spec, ok := s.server(name)
	if !ok || spec.URL != "" {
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
	if _, ok := s.server(name); !ok {
		return fmt.Errorf("unknown mcp server %q", name)
	}
	spec, err := s.resolved(name)
	if err != nil {
		return err
	}
	var creds *oauthex.ClientCredentials
	if oc := spec.OAuthClient; oc != nil && config.OAuth(spec) {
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

func key(server string) string { return "oauth/" + server }

func (t tokens) Load(server string) (string, bool, error) {
	return secrets.Lookup(t.store, key(server))
}
func (t tokens) Save(server, v string) error { return t.store.Set(key(server), v) }
func (t tokens) Forget(server string) error  { return t.store.Delete(key(server)) }

const TrialTimeout = 90 * time.Second

type Trial struct {
	Tools       []mcp.Tool `json:"tools,omitempty"`
	NeedsSignIn bool       "json:\"needsSignIn,omitempty\" desc:\"NeedsSignIn means it couldn't be tried further without credentials\\n(`auth login <name>`, then `plugins check <name>`).\""
	Warnings    []string   `json:"warnings,omitempty"`
}

func (s *Set) Try(ctx context.Context, name string, spec *mcp.ServerSpec, strict bool) (Trial, error) {
	var t Trial
	conn := s
	if spec != nil {
		c := *s
		list := append(slices.DeleteFunc(slices.Clone(s.Listed()), func(p Plugin) bool { return p.Name == name }),
			Plugin{Name: name, Spec: *spec})
		c.Listed = func() []Plugin { return list }
		conn = &c
	}
	ctx, cancel := context.WithTimeout(ctx, TrialTimeout)
	defer cancel()
	session, err := conn.Connect(ctx, name)
	if errors.Is(err, mcp.ErrNeedsReauth) {
		t.NeedsSignIn = true
		if spec != nil && spec.URL != "" {
			if err := probeURL(ctx, spec.URL); err != nil {
				return t, fmt.Errorf("can't reach %s: %w", spec.URL, err)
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

const PathSeparators = "/" + string(filepath.Separator)

func rooted(path string) bool {
	return filepath.IsAbs(path) || filepath.VolumeName(path) != "" || path != "" && strings.ContainsRune(PathSeparators, rune(path[0]))
}

func InsideDir(base, rel string) bool {
	r, err := filepath.Rel(base, filepath.Join(base, rel))
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

func (m Manifest) spec(dir string) mcp.ServerSpec {
	cmd := m.Command
	if !filepath.IsAbs(cmd) && strings.ContainsAny(cmd, PathSeparators) {
		cmd = filepath.Join(dir, cmd)
	}
	return mcp.ServerSpec{Description: m.Description, Command: cmd, Args: m.Args, Env: m.Env, Pairing: m.Pairing, Dir: dir}
}

func (s *Set) Managed(spec mcp.ServerSpec) bool {
	if spec.Dir == "" {
		return false
	}
	d := filepath.Clean(spec.Dir)
	return filepath.Dir(d) == s.Dir && names.Valid(filepath.Base(d))
}

func (s *Set) Stage(name, src string) (staging string, err error) {
	if !names.Valid(name) {
		return "", notAName(name)
	}
	if src, err = filepath.Abs(src); err != nil {
		return "", err
	}
	if src, err = filepath.EvalSymlinks(src); err != nil {
		return "", err
	}
	if _, err := ReadManifest(src); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", err
	}
	if staging, err = os.MkdirTemp(s.Dir, stagingPrefix(name)); err != nil {
		return "", err
	}
	if err := copyTree(src, staging); err != nil {
		_ = os.RemoveAll(staging)
		return "", fmt.Errorf("copy %s: %w", src, err)
	}
	return staging, nil
}

func stagingPrefix(name string) string { return ".staging-" + name + "-" }

func (s *Set) install(ctx context.Context, name, staging string) (spec config.Server, trial Trial, err error) {
	if filepath.Dir(staging) != s.Dir || !strings.HasPrefix(filepath.Base(staging), stagingPrefix(name)) {
		return spec, trial, fmt.Errorf("%s isn't a folder staged for %s", staging, name)
	}
	m, err := ReadManifest(staging)
	if err == nil {
		staged := m.spec(staging)
		if err = config.ValidateServer(name, staged); err == nil {
			if trial, err = s.Try(ctx, name, &staged, true); err != nil {
				err = fmt.Errorf("trial failed, nothing installed: %w", err)
			}
		}
	}
	if err != nil {
		_ = os.RemoveAll(staging)
		return spec, trial, err
	}
	return config.Server{ServerSpec: m.spec(filepath.Join(s.Dir, name)), Permissions: m.Permissions}, trial, nil
}

func placeFolder(staging, final string) (finish func(ok bool), err error) {
	old := final + ".old"
	_ = os.RemoveAll(old)
	hadOld := false
	if _, err := os.Stat(final); err == nil {
		if err := os.Rename(final, old); err != nil {
			return nil, err
		}
		hadOld = true
	}
	if err := os.Rename(staging, final); err != nil {
		if hadOld {
			_ = os.Rename(old, final)
		}
		return nil, err
	}
	finish = func(ok bool) {
		if ok {
			_ = os.RemoveAll(old)
			return
		}
		_ = os.RemoveAll(final)
		if hadOld {
			_ = os.Rename(old, final)
		}
	}
	return finish, nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if rooted(link) || !InsideDir(src, filepath.Join(filepath.Dir(rel), link)) {
				return fmt.Errorf("symlink %s points outside the folder (%s); replace it with a copy", rel, link)
			}
			return copyLink(path, link, target)
		case info.Mode().IsRegular():
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(target, b, info.Mode().Perm())
		}
		return nil
	})
}

func notAName(name string) error {
	return fmt.Errorf("%q can't name a plugin: lowercase letters, digits and dashes", name)
}
