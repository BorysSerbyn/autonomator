// Package engine is the core behind the autono commands: it loads the
// config and plugins, resolves routines' settings and readiness, runs them
// (taking turns, honouring trust and the LLM budgets, recording run status,
// history, and notifications of what turns red) and runs the scheduler. It knows nothing
// of the command line; internal/cli is its frontend.
package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/routines"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// App is the engine on one data folder: the config, and the plugins and
// their servers. Commands load one when they need it.
type App struct {
	Config  config.Config
	Layout  Layout
	Plugins *plugins.Set
	// builtin are the plugins the app was loaded with, without accounts.
	builtin []pluginapi.Plugin
}

// Load loads the config at path over the plugins' defaults and wires the
// plugins it's given (the app's, the ones every app ships with included: the
// engine adds none); secrets is where secrets are kept.
func Load(path string, list []pluginapi.Plugin, secrets secrets.Store) (*App, error) {
	files := LayoutOf(path)
	base := map[string]pluginapi.ServerSpec{}
	for _, p := range list {
		if p.External != nil {
			base[p.Name] = *p.External
		}
	}
	cfg, err := config.Load(path, base)
	if err != nil {
		return nil, err
	}
	set, err := plugins.New(&cfg, list, secrets, product.Command, product.Version, files.Locks())
	if err != nil {
		return nil, err
	}
	a := &App{Config: cfg, Layout: files, Plugins: set, builtin: list}
	set.Serve = func(p pluginapi.Plugin, run plugins.Run) (*sdk.Server, error) {
		return p.InProcess.Serve(a.host(p, run))
	}
	return a, nil
}

// LoadForEdit takes the edit lock, then loads the app (so its config is read
// under the lock). Commands that change routines or plugins hold it for the
// whole change: their check-then-write steps ("create unless it exists",
// "delete the file, then its settings") stay whole when frontends, tool calls
// and terminals change things at the same time. unlock releases it.
func LoadForEdit(path string, plugins []pluginapi.Plugin, secrets secrets.Store) (a *App, unlock func(), err error) {
	files := LayoutOf(path)
	if err := os.MkdirAll(files.Data(), 0o700); err != nil {
		return nil, nil, err
	}
	unlock, err = filelock.Lock(files.EditLock(), true)
	if err != nil {
		return nil, nil, err
	}
	if a, err = Load(path, plugins, secrets); err != nil {
		unlock()
		return nil, nil, err
	}
	// Before any change: routines from before trust existed get trusted as
	// they are, never ones made or changed from here on.
	if err := a.InitTrust(); err != nil {
		unlock()
		return nil, nil, err
	}
	return a, unlock, nil
}

// Servers is every server a routine reaches: its own, and those its plugins
// connect to (pluginapi.InProcess.Uses), followed through.
func (a *App) Servers(r routines.Routine) []string {
	out := slices.Clone(r.Servers)
	for i := 0; i < len(out); i++ { // out grows as plugins add theirs
		if p, ok := a.Plugins.InProcess(out[i]); ok && p.InProcess.Uses != nil {
			for _, s := range p.InProcess.Uses(a.host(p, plugins.Run{})) {
				if s != "" && !slices.Contains(out, s) {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

// host is p's host for a session serving run (zero outside one).
func (a *App) host(p pluginapi.Plugin, run plugins.Run) *host {
	return &host{plugin: p, a: a, dataDir: a.Layout.PluginData(p.Name), run: run}
}

// host is the engine side of pluginapi.Host for one in-process plugin.
// One is made per session, so it knows the run the session is for.
type host struct {
	plugin  pluginapi.Plugin
	a       *App
	dataDir string
	run     plugins.Run
}

// Connect is how r's run, in folder, connects to its servers; id is its
// history ID ("" when checking r).
func (a *App) Connect(r routines.Routine, folder, id string) llm.Connect {
	run := plugins.Run{Run: pluginapi.Run{Routine: r.Name, ID: id, Folder: folder}, Plugins: r.Plugins}
	return func(ctx context.Context, server string) (*mcp.Session, error) {
		return a.Plugins.ConnectFor(ctx, server, run)
	}
}

func (h *host) DataDir() (string, error) {
	if err := os.MkdirAll(h.dataDir, 0o700); err != nil {
		return "", err
	}
	return h.dataDir, nil
}

// Run is the run without the routine's plugin sections: each plugin reads
// its own (RoutineConfig).
func (h *host) Run() pluginapi.Run { return h.run.Run }

func (h *host) RoutineConfig(v any) error {
	section, ok := h.run.Plugins[h.plugin.Name]
	if !ok {
		return nil
	}
	if err := yamlfile.DecodeStrict(section, v); err != nil {
		return fmt.Errorf("autonomator.plugins.%s: %w", h.plugin.Name, err)
	}
	return nil
}

// Connect opens a session to another plugin for this one's own use: it isn't
// part of the routine's run (the routine didn't list it, and its calls don't
// go through the run's gateway), so it serves no run.
func (h *host) Connect(ctx context.Context, name string) (*mcp.Session, error) {
	return h.a.Plugins.Connect(ctx, name)
}

// AppServerCommand is the command ConnectApp starts: this executable serving
// the app's MCP server, read-only, on the config at path. Tests replace it.
var AppServerCommand = func(path string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.Command(exe, "--config", path, "mcp", "serve", "--read-only"), nil
}

// ConnectApp opens a session to the app's own MCP server, read-only, over
// stdio. Like Connect, it serves no run.
func (h *host) ConnectApp(ctx context.Context) (*mcp.Session, error) {
	cmd, err := AppServerCommand(h.a.Layout.Config())
	if err != nil {
		return nil, err
	}
	client := sdk.NewClient(&sdk.Implementation{Name: product.Command, Version: product.Version}, nil)
	s, err := client.Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect to the app's MCP server: %w", err)
	}
	return s, nil
}

func (h *host) Config(v any) error { return h.a.Config.DecodePlugin(h.plugin.Name, v) }

func (h *host) AppName() string { return product.Name }

// Secret is a secret the plugin declared (plugins.Set.Secret).
func (h *host) Secret(name string) (string, error) { return h.a.Plugins.Secret(h.plugin, name) }

// Settings are the app-wide settings' effective values, read from the
// config file now.
func (a *App) Settings() (settings.Values, error) {
	return (settings.Store{Path: a.Layout.Config()}).Values()
}

// Memories is the store of what routines are told to remember.
func (a *App) Memories() memory.Store {
	return memory.Store{Dir: a.Layout.Memories()}
}
