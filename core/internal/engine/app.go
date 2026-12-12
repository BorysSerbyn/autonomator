package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/signin"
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

type App struct {
	Config    config.Config
	Layout    Layout
	Plugins   *plugins.Set
	Processes apps.Processes
	builtin   []pluginapi.Plugin

	signIns      sync.Map
	signInsOnce  sync.Once
	knownSignIns *signin.Set
}

func Load(path string, list []pluginapi.Plugin, secrets secrets.Store) (*App, error) {
	files := LayoutOf(path)
	_ = files.MoveFormerPaths()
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
	set, err := plugins.New(&cfg, list, secrets, path, files.Plugins(), files.Locks())
	if err != nil {
		return nil, err
	}
	a := &App{Config: cfg, Layout: files, Plugins: set, Processes: apps.System, builtin: list}
	for _, f := range onLoad {
		f(a)
	}
	set.Serve = func(p pluginapi.Plugin, run plugins.Run) (*sdk.Server, error) {
		return p.InProcess.Serve(a.host(p, run))
	}
	return a, nil
}

var onLoad []func(a *App)

func (a *App) Servers(r routines.Routine) []string {
	out := slices.Clone(r.Servers)
	for i := 0; i < len(out); i++ {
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

func (a *App) host(p pluginapi.Plugin, run plugins.Run) *host {
	return &host{plugin: p, a: a, dataDir: a.Layout.PluginData(p.Name), run: run}
}

type host struct {
	plugin  pluginapi.Plugin
	a       *App
	dataDir string
	run     plugins.Run
}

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

func (h *host) Connect(ctx context.Context, name string) (*mcp.Session, error) {
	return h.a.Plugins.Connect(ctx, name)
}

var AppServerCommand = func(path string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.Command(exe, "--config", path, "mcp", "serve", "--read-only"), nil
}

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

func (h *host) Secret(name string) (string, error) { return h.a.Plugins.Secret(h.plugin, name) }

func (a *App) Settings() (settings.Values, error) {
	return (settings.Store{Path: a.Layout.Config()}).Values()
}

func (a *App) Memories() memory.Store {
	return memory.Store{Dir: a.Layout.Memories()}
}
