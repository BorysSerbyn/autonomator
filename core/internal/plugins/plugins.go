// Package plugins is the app's plugins, the servers the config adds and
// the accounts of either: finding, trying and installing them, the apps
// they need, and connecting to them through internal/mcp, secrets filled in.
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

	"github.com/modelcontextprotocol/go-sdk/oauthex"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// Run is the routine run an in-process server's session serves (zero
// outside one), with the routine's autonomator.plugins sections by plugin.
type Run struct {
	pluginapi.Run
	Plugins map[string]any
}

// Set is the app's plugins and servers.
type Set struct {
	// Servers are the external servers by name, accounts' included.
	Servers map[string]pluginapi.ServerSpec
	// List is the plugins, each account of one a plugin of its own.
	List []pluginapi.Plugin
	// Accounts are, by account, what each is an account of.
	Accounts map[string]string
	Secrets  secrets.Store
	Client   *mcp.Client
	// Serve builds an in-process plugin's server for a session's run.
	Serve func(p pluginapi.Plugin, run Run) (*sdk.Server, error)
	Apps  Apps
	// Config is the config file's path; Dir the folder plugin folders are
	// installed in.
	Config, Dir string
}

// New is the set of plugins and cfg's servers and accounts, cfg at path;
// lockDir holds the OAuth refresh locks.
func New(cfg *config.Config, plugins []pluginapi.Plugin, store secrets.Store, path, dir, lockDir string) (*Set, error) {
	for _, p := range plugins {
		if _, clash := cfg.MCPServers[p.Name]; clash && p.InProcess != nil {
			return nil, fmt.Errorf("config mcpServers.%s clashes with the in-process %s plugin; use another name", p.Name, p.Name)
		}
	}
	list, err := resolveAccounts(cfg, plugins)
	if err != nil {
		return nil, err
	}
	return &Set{Servers: cfg.MCPServers, List: list, Accounts: cfg.Accounts, Secrets: store, Config: path, Dir: dir,
		Client: &mcp.Client{Name: product.Command, Version: product.Version, Tokens: tokens{store}, LockDir: lockDir},
		Apps:   Apps{Running: appRunning, Open: openApp, StartWait: 20 * time.Second}}, nil
}

// resolveAccounts makes each account in cfg a plugin or server of its own:
// its plugin or server under its name, reading its own secrets
// (config.AccountSpec), and its own config section or else its plugin's.
func resolveAccounts(cfg *config.Config, plugins []pluginapi.Plugin) ([]pluginapi.Plugin, error) {
	out := slices.Clone(plugins)
	names := make([]string, 0, len(cfg.Accounts))
	for name := range cfg.Accounts {
		names = append(names, name)
	}
	slices.Sort(names)
	var errs []error
	for _, name := range names {
		of := cfg.Accounts[name]
		bad := func(format string, args ...any) {
			errs = append(errs, fmt.Errorf("config accounts.%s: "+format, append([]any{name}, args...)...))
		}
		if slices.ContainsFunc(plugins, func(p pluginapi.Plugin) bool { return p.Name == name }) {
			bad("%s is a plugin's name; use another", name)
			continue
		}
		if base, ok := cfg.Accounts[of]; ok {
			bad("%s is an account itself (of %s); make it an account of %s", of, base, base)
			continue
		}
		i := slices.IndexFunc(plugins, func(p pluginapi.Plugin) bool { return p.Name == of })
		spec, server := cfg.MCPServers[of]
		switch {
		case i < 0 && !server:
			bad("no plugin %q", of)
			continue
		case i >= 0 && plugins[i].InProcess != nil:
			p := plugins[i]
			p.Name = name
			out = append(out, p)
			if _, own := cfg.Plugins[name]; !own {
				if section, ok := cfg.Plugins[of]; ok {
					cfg.Plugins[name] = section
				}
			}
			continue
		}
		acct := config.AccountSpec(name, spec)
		cfg.MCPServers[name] = acct
		if perms, ok := cfg.Permissions[of]; ok {
			cfg.Permissions[name] = slices.Clone(perms)
		}
		if i >= 0 {
			p := plugins[i]
			p.Name, p.External = name, &acct
			out = append(out, p)
		}
	}
	return out, errors.Join(errs...)
}

// Find is an installed plugin by name.
func (s *Set) Find(name string) (pluginapi.Plugin, bool) {
	i := slices.IndexFunc(s.List, func(p pluginapi.Plugin) bool { return p.Name == name })
	if i < 0 {
		return pluginapi.Plugin{}, false
	}
	return s.List[i], true
}

// InProcess is an in-process plugin by name.
func (s *Set) InProcess(name string) (pluginapi.Plugin, bool) {
	p, ok := s.Find(name)
	return p, ok && p.InProcess != nil
}

// Known is whether a name is an in-process plugin or a server.
func (s *Set) Known(name string) bool {
	_, inProcess := s.InProcess(name)
	_, server := s.Servers[name]
	return inProcess || server
}

// AccountsOf are the accounts of a plugin or added server, sorted.
func (s *Set) AccountsOf(name string) []string {
	var out []string
	for acct, of := range s.Accounts {
		if of == name {
			out = append(out, acct)
		}
	}
	slices.Sort(out)
	return out
}

// SignsIn is whether a plugin or server has secrets or an OAuth sign-in.
func (s *Set) SignsIn(name string) bool {
	if p, ok := s.InProcess(name); ok {
		return len(p.InProcess.Secrets) > 0
	}
	srv, ok := s.Servers[name]
	return ok && config.SignsIn(srv)
}

// validName refuses a name that can't name what (a plugin, an account).
func validName(name, what string) error {
	if !config.ValidName(name) {
		return fmt.Errorf("%q can't name %s: lowercase letters, digits and dashes", name, what)
	}
	return nil
}

// AddAccount adds name to the config as an account of the plugin (or added
// server) of: of must sign in to something, and not be an account itself.
func (s *Set) AddAccount(name, of string) error {
	if err := validName(name, "an account"); err != nil {
		return err
	}
	if base, ok := s.Accounts[name]; ok {
		return fmt.Errorf("%s is already an account of %s", name, base)
	}
	if _, ok := s.Find(name); ok || s.Known(name) {
		return fmt.Errorf("%q is already a plugin; choose another name", name)
	}
	if base, ok := s.Accounts[of]; ok {
		return fmt.Errorf("%s is itself an account of %s: add an account of %s", of, base, base)
	}
	if !s.SignsIn(of) {
		if !s.Known(of) {
			return fmt.Errorf("no plugin %q", of)
		}
		return fmt.Errorf("%s has no credentials of its own: an account of it would be the same server again", of)
	}
	return config.SetAccount(s.Config, name, of)
}

// Add adds the server name to the config, as spec says or (dir) installed
// from a plugin folder, once a trial of it works; perms are what the OS
// must allow it. It replaces one of that name only with replace. trying is
// called once the name is free, before the trial.
func (s *Set) Add(ctx context.Context, name string, spec pluginapi.ServerSpec, perms []string, dir string, replace bool, trying func()) (server config.Server, trial Trial, err error) {
	if of, ok := s.Accounts[name]; ok {
		return server, trial, fmt.Errorf("%q is an account of %s; choose another name", name, of)
	}
	if err := validName(name, "a plugin"); err != nil {
		return server, trial, err
	}
	if _, ok := s.InProcess(name); ok {
		return server, trial, fmt.Errorf("%q is a built-in plugin; choose another name", name)
	}
	prev, exists := s.Servers[name]
	if exists && !replace {
		return server, trial, fmt.Errorf("%q already exists; use --replace to replace it", name)
	}
	if c := spec.Command; c != "" && strings.ContainsAny(c, PathSeparators) && !filepath.IsAbs(c) {
		return server, trial, fmt.Errorf("--command %q: use an absolute path (it runs from the scheduler, not from here)", c)
	}
	trying()
	if server.Permissions, err = permissions.Check("--permission", perms); err != nil {
		return server, trial, err
	}
	finish := func(bool) {}
	if dir != "" {
		if spec.URL != "" || spec.Command != "" || len(spec.Args)+len(spec.Env)+len(spec.Headers)+len(perms) > 0 {
			return server, trial, errors.New("--dir takes everything from the folder's plugin.yaml; don't combine it with --url, --command, --arg, --env, --header or --permission")
		}
		if server, trial, finish, err = s.install(ctx, name, dir); err != nil {
			return server, trial, err
		}
	} else {
		if err := config.ValidateServer(name, spec); err != nil {
			return server, trial, err
		}
		if trial, err = s.Try(ctx, name, &spec, false); err != nil {
			return server, trial, fmt.Errorf("trial failed, nothing added: %w", err)
		}
		server.ServerSpec = spec
	}
	if err := config.SetServer(s.Config, name, server); err != nil {
		finish(false)
		return server, trial, err
	}
	finish(true)
	// A replaced plugin folder the new definition no longer uses.
	if exists && s.Managed(prev) && filepath.Clean(prev.Dir) != filepath.Clean(server.Dir) {
		_ = os.RemoveAll(prev.Dir)
	}
	return server, trial, nil
}

// Remove removes an account (of what) or an added server from the config,
// then forgets its credentials (forget; all: an account's app credentials
// too) and deletes its plugin folder. A removed override of a built-in
// preset returns the preset, which applies again, its credentials kept.
func (s *Set) Remove(name string, forget func(name string, all bool) error) (accountOf string, preset *pluginapi.ServerSpec, err error) {
	if of, ok := s.Accounts[name]; ok {
		if _, err := config.RemoveAccount(s.Config, name); err != nil {
			return "", nil, err
		}
		if err := forget(name, true); err != nil {
			return "", nil, errors.Join(fmt.Errorf("removed %s, but couldn't forget its credentials", name), err)
		}
		return of, nil, nil
	}
	p, bundled := s.Find(name)
	if bundled && p.InProcess != nil {
		return "", nil, fmt.Errorf("%q is a built-in plugin; it can't be removed", name)
	}
	if accts := s.AccountsOf(name); len(accts) > 0 && !bundled {
		return "", nil, fmt.Errorf("%s has accounts (%s): remove them first", name, strings.Join(accts, ", "))
	}
	spec := s.Servers[name]
	removed, err := config.RemoveServer(s.Config, name)
	if err != nil {
		return "", nil, err
	}
	// Only once it's out of config: credentials and its folder.
	if removed && !bundled {
		if err := forget(name, false); err != nil {
			return "", nil, fmt.Errorf("removed %s, but couldn't forget its credentials: %w", name, err)
		}
	}
	if removed && s.Managed(spec) {
		if err := os.RemoveAll(spec.Dir); err != nil {
			return "", nil, fmt.Errorf("removed %s, but not its folder: %w", name, err)
		}
	}
	switch {
	case !removed && bundled:
		return "", nil, fmt.Errorf("%q is a built-in preset, not added in config; it can't be removed", name)
	case !removed:
		return "", nil, fmt.Errorf("no plugin %q in config", name)
	}
	return "", p.External, nil
}

// SecretKey is the secrets-store key of an in-process plugin's secret:
// namespaced by plugin, unlike the keys external servers reference.
func SecretKey(plugin, name string) string { return "plugin/" + plugin + "/" + name }

// Secret is an in-process plugin's secret; one it didn't declare is refused,
// so a plugin can only read its own.
func (s *Set) Secret(p pluginapi.Plugin, name string) (string, error) {
	if !slices.ContainsFunc(p.InProcess.Secrets, func(sec pluginapi.SecretSpec) bool { return sec.Name == name }) {
		return "", fmt.Errorf("plugin %s didn't declare secret %q", p.Name, name)
	}
	return s.secret(p.Name, SecretKey(p.Name, name), name)
}

// secret is the secret under key; a missing one (name) needs a sign-in.
func (s *Set) secret(server, key, name string) (string, error) {
	v, err := s.Secrets.Get(key)
	if errors.Is(err, secrets.ErrNotFound) {
		return "", &mcp.NeedsReauthError{Server: server, Cause: fmt.Errorf("secret %q not set", name)}
	}
	return v, err
}

// Connect opens a session to a plugin or server, for no routine run.
func (s *Set) Connect(ctx context.Context, name string) (*mcp.Session, error) {
	return s.ConnectFor(ctx, name, Run{})
}

// ConnectFor opens a session to a plugin or server for a routine's run,
// opening the apps its plugin needs first.
func (s *Set) ConnectFor(ctx context.Context, name string, run Run) (*mcp.Session, error) {
	if err := s.openAppsOf(ctx, name); err != nil {
		return nil, fmt.Errorf("connect %s: %w", name, err)
	}
	if p, ok := s.InProcess(name); ok {
		srv, err := s.Serve(p, run)
		if err != nil {
			return nil, fmt.Errorf("start %s: %w", name, err)
		}
		return s.Client.Serve(ctx, name, srv)
	}
	spec, err := s.resolved(name)
	if err != nil {
		return nil, err
	}
	return s.Client.Connect(ctx, name, spec)
}

// resolved is the server name's spec with its secrets filled in.
func (s *Set) resolved(name string) (pluginapi.ServerSpec, error) {
	spec, ok := s.Servers[name]
	if !ok {
		return spec, fmt.Errorf("unknown plugin %q", name)
	}
	if config.OAuth(spec) {
		spec.Auth = pluginapi.AuthOAuth // what mcp takes for OAuth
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

// Pair connects to a local server without its secrets and lists its tools,
// so one that issues its own credential (ServerSpec.Pairing) asks for approval.
func (s *Set) Pair(ctx context.Context, name string) error {
	spec, ok := s.Servers[name]
	if !ok || spec.URL != "" {
		return fmt.Errorf("%s is not a local server", name)
	}
	env := map[string]string{}
	for k, v := range spec.Env {
		if !strings.Contains(v, "{") { // leave out the ones that need secrets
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

// Login signs in to a remote server, signIn showing me its sign-in page.
func (s *Set) Login(ctx context.Context, name string, signIn func(url string) (string, error)) error {
	if _, ok := s.Servers[name]; !ok {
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

// tokens keeps servers' OAuth sign-ins in the secrets store.
type tokens struct{ store secrets.Store }

func key(server string) string { return "oauth/" + server }

func (t tokens) Load(server string) (string, bool, error) {
	return secrets.Lookup(t.store, key(server))
}
func (t tokens) Save(server, v string) error { return t.store.Set(key(server), v) }
func (t tokens) Forget(server string) error  { return t.store.Delete(key(server)) }

// Apps looks for and opens the apps plugins need.
type Apps struct {
	Running func(process string) bool
	Open    func(path string) error
	// StartWait is how long opening one waits for its process to show.
	StartWait time.Duration
}

// AppsOf are the apps the plugin named server needs: App, then Apps.
func (s *Set) AppsOf(server string) []pluginapi.App {
	p, ok := s.Find(server)
	if !ok {
		return nil
	}
	var out []pluginapi.App
	if p.App != nil {
		out = append(out, *p.App)
	}
	return append(out, p.Apps...)
}

// FindApp is the app `plugins open-app` names (a plugin's first, or one by
// its name), and the plugin that needs it.
func (s *Set) FindApp(name string) (app pluginapi.App, plugin string, ok bool) {
	if apps := s.AppsOf(name); len(apps) > 0 {
		return apps[0], name, true
	}
	for _, p := range s.List {
		for _, app := range s.AppsOf(p.Name) {
			if strings.EqualFold(app.Name, name) {
				return app, p.Name, true
			}
		}
	}
	return pluginapi.App{}, "", false
}

// AppRunning reports whether app is running.
func (a Apps) AppRunning(app pluginapi.App) bool { return a.Running(app.Process) }

// OpenApp opens app unless it's running, and waits for its process; the
// error says why it isn't running (not installed, didn't start).
func (a Apps) OpenApp(ctx context.Context, app pluginapi.App) error {
	if a.Running(app.Process) {
		return nil
	}
	if _, err := os.Stat(app.Path); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s isn't running, and isn't installed (no %s)", app.Name, app.Path)
	}
	if err := a.Open(app.Path); err != nil {
		return fmt.Errorf("%s isn't running, and opening it failed: %w", app.Name, err)
	}
	deadline := time.Now().Add(a.StartWait)
	for !a.Running(app.Process) {
		if time.Now().After(deadline) {
			return fmt.Errorf("%s isn't running: it didn't start within %s of opening it", app.Name, a.StartWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return nil
}

// openAppsOf opens the apps the server's plugin needs: one bridging to an
// app that's quit would never answer.
func (s *Set) openAppsOf(ctx context.Context, server string) error {
	for _, app := range s.AppsOf(server) {
		if len(app.Tools) > 0 {
			continue // the plugin answers without it
		}
		if err := s.Apps.OpenApp(ctx, app); err != nil {
			return err
		}
	}
	return nil
}

// trialTimeout bounds a trial: starting the server (a first `npx`/`uvx` run
// downloads packages), the handshake and listing tools.
const trialTimeout = 90 * time.Second

// Tool is one of a plugin's tools, as a routine would see it.
type Tool struct {
	Name string `json:"name"`
	// ReadOnly tools run in dry runs; the others are writes (intercepted).
	ReadOnly bool `json:"readOnly"`
	// Annotated is whether the tool declares annotations (readOnlyHint) at all.
	Annotated bool `json:"annotated"`
}

// Trial is what trying a plugin found.
type Trial struct {
	Tools []Tool `json:"tools,omitempty"`
	// NeedsSignIn means it couldn't be tried further without credentials
	// (`auth login <name>`, then `plugins check <name>`).
	NeedsSignIn bool     `json:"needsSignIn,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
}

// Try connects to a server (spec, or the configured one when nil) and
// checks its tools; strict (plugin folders) requires annotations on each,
// which otherwise only warns (they're treated as writes).
func (s *Set) Try(ctx context.Context, name string, spec *pluginapi.ServerSpec, strict bool) (Trial, error) {
	var t Trial
	conn := s
	if spec != nil {
		c := *s
		c.Servers = maps.Clone(s.Servers)
		c.Servers[name] = *spec
		conn = &c
	}
	ctx, cancel := context.WithTimeout(ctx, trialTimeout)
	defer cancel()
	session, err := conn.Connect(ctx, name)
	if errors.Is(err, mcp.ErrNeedsReauth) {
		t.NeedsSignIn = true
		// Not signed in yet, so the server can't be tried; at least its URL must answer.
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
	var problems, unannotated []string
	seen := map[string]bool{}
	for _, tool := range list.Tools {
		if seen[tool.Name] {
			problems = append(problems, fmt.Sprintf("tool %q is listed twice", tool.Name))
		}
		seen[tool.Name] = true
		if err := checkInputSchema(tool.InputSchema); err != nil {
			problems = append(problems, fmt.Sprintf("tool %q: %v", tool.Name, err))
		}
		pt := Tool{Name: tool.Name, Annotated: tool.Annotations != nil}
		if pt.Annotated {
			pt.ReadOnly = tool.Annotations.ReadOnlyHint
		} else {
			unannotated = append(unannotated, tool.Name)
		}
		t.Tools = append(t.Tools, pt)
	}
	sort.Slice(t.Tools, func(i, j int) bool { return t.Tools[i].Name < t.Tools[j].Name })
	if len(list.Tools) == 0 {
		problems = append(problems, "it offers no tools")
	}
	if len(unannotated) > 0 {
		msg := "tools without annotations: " + strings.Join(unannotated, ", ")
		if strict {
			problems = append(problems, msg+" (declare readOnlyHint on every tool: true for reads, false for writes; dry runs depend on it)")
		} else {
			t.Warnings = append(t.Warnings, msg+" (treated as writes: dry runs intercept them)")
		}
	}
	if len(problems) > 0 {
		return t, errors.New(strings.Join(problems, "; "))
	}
	return t, nil
}

// probeURL checks a URL answers HTTP at all (any status: an MCP server
// wanting sign-in answers 401).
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

// checkInputSchema requires an object schema, as MCP does.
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

// ManifestFile describes how to start a plugin folder's server.
const ManifestFile = "plugin.yaml"

// Manifest is a plugin folder's plugin.yaml. Each field's guide tag is
// what it means, for `guide plugins`.
type Manifest struct {
	Description string            `yaml:"description" guide:"What the server is for, shown by plugins list."`
	Command     string            `yaml:"command" guide:"Required. The command that starts the server (stdio). A relative path (./server) resolves inside the folder; otherwise an absolute path, or a command on PATH such as python3 or npx."`
	Args        []string          `yaml:"args" guide:"The command's arguments."`
	Env         map[string]string `yaml:"env" guide:"Its environment, NAME: value. A value may reference a secret as {key}, which auth login <name> asks for."`
	Pairing     string            `yaml:"pairing" guide:"For a server that issues its own credential on first contact (an approval dialog, then a key shown once): what to do to approve it. auth login then starts the server first, shows this, and asks for the credential, which must be a secret its env references."`
	Permissions []string          `yaml:"permissions" guide:"What the OS must allow the server before its tools can work (see Permissions below). Routines that use it need them too: trusting one covers them, and while one isn't granted it doesn't run."`
}

// ReadManifest reads the plugin folder dir's manifest.
func ReadManifest(dir string) (Manifest, error) {
	var m Manifest
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return m, fmt.Errorf("a plugin folder needs a %s (command, args, env, description): %w", ManifestFile, err)
	}
	if err := yamlfile.DecodeStrict(raw, &m); err != nil {
		return m, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	if m.Command == "" {
		return m, fmt.Errorf("%s: command is required", ManifestFile)
	}
	if m.Permissions, err = permissions.Check(ManifestFile, m.Permissions); err != nil {
		return m, err
	}
	if c := m.Command; !filepath.IsAbs(c) && strings.ContainsAny(c, PathSeparators) && !insideDir(".", c) {
		return m, fmt.Errorf("%s: command %q points outside the folder", ManifestFile, c)
	}
	return m, nil
}

// PathSeparators are what separates a path's parts: / everywhere, and the
// OS's own (\ on Windows), so a command with either is a path, not a name.
const PathSeparators = "/" + string(filepath.Separator)

// rooted is whether path doesn't depend on the folder it's in: absolute, or
// on Windows starting at a drive's root (/etc/hosts) or naming a drive.
func rooted(path string) bool {
	return filepath.IsAbs(path) || filepath.VolumeName(path) != "" || path != "" && strings.ContainsRune(PathSeparators, rune(path[0]))
}

// insideDir reports whether rel, relative to base, stays inside base.
func insideDir(base, rel string) bool {
	r, err := filepath.Rel(base, filepath.Join(base, rel))
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

// spec is the server for the manifest's folder installed at dir. A relative
// command path (./server) is resolved inside the folder.
func (m Manifest) spec(dir string) pluginapi.ServerSpec {
	cmd := m.Command
	if !filepath.IsAbs(cmd) && strings.ContainsAny(cmd, PathSeparators) {
		cmd = filepath.Join(dir, cmd)
	}
	return pluginapi.ServerSpec{Description: m.Description, Command: cmd, Args: m.Args, Env: m.Env, Pairing: m.Pairing, Dir: dir}
}

// Managed reports whether a server runs from a plugin folder the app
// installed: exactly one level inside Dir, under a valid name.
func (s *Set) Managed(spec pluginapi.ServerSpec) bool {
	if spec.Dir == "" {
		return false
	}
	d := filepath.Clean(spec.Dir)
	return filepath.Dir(d) == s.Dir && config.ValidName(filepath.Base(d))
}

// install copies a plugin folder to a staging copy in Dir, tries it, and
// only then moves it into place as name, an older copy kept aside:
// finish(true) drops it once the config points at the new one,
// finish(false) puts it back. On any failure nothing changes.
func (s *Set) install(ctx context.Context, name, src string) (spec config.Server, trial Trial, finish func(ok bool), err error) {
	dir := s.Dir
	if src, err = filepath.Abs(src); err != nil {
		return spec, trial, nil, err
	}
	if src, err = filepath.EvalSymlinks(src); err != nil { // the folder itself may be a link
		return spec, trial, nil, err
	}
	m, err := ReadManifest(src)
	if err != nil {
		return spec, trial, nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return spec, trial, nil, err
	}
	staging, err := os.MkdirTemp(dir, ".staging-"+name+"-")
	if err != nil {
		return spec, trial, nil, err
	}
	defer func() { _ = os.RemoveAll(staging) }() // gone once moved into place
	if err := copyTree(src, staging); err != nil {
		return spec, trial, nil, fmt.Errorf("copy %s: %w", src, err)
	}
	staged := m.spec(staging)
	if err := config.ValidateServer(name, staged); err != nil {
		return spec, trial, nil, err
	}
	if trial, err = s.Try(ctx, name, &staged, true); err != nil {
		return spec, trial, nil, fmt.Errorf("trial failed, nothing installed: %w", err)
	}
	final := filepath.Join(dir, name)
	old := final + ".old"
	_ = os.RemoveAll(old)
	hadOld := false
	if _, err := os.Stat(final); err == nil {
		if err := os.Rename(final, old); err != nil {
			return spec, trial, nil, err
		}
		hadOld = true
	}
	if err := os.Rename(staging, final); err != nil {
		if hadOld {
			_ = os.Rename(old, final)
		}
		return spec, trial, nil, err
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
	return config.Server{ServerSpec: m.spec(final), Permissions: m.Permissions}, trial, finish, nil
}

// copyTree copies a folder (files, folders and symlinks, keeping modes),
// leaving out .git. Symlinks must stay inside the folder, so the copy never
// depends on where it came from.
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
			if rooted(link) || !insideDir(src, filepath.Join(filepath.Dir(rel), link)) {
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
		return nil // sockets, devices: not part of a plugin
	})
}
