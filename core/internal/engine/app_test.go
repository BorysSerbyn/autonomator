package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

func notesPlugin() pluginapi.Plugin {
	return pluginapi.Plugin{
		Name: "notes",
		InProcess: &pluginapi.InProcess{
			Secrets: []pluginapi.SecretSpec{{Name: "api-key", Prompt: "Token"}},
			Serve: func(h pluginapi.Host) (*sdk.Server, error) {
				var cfg struct {
					Space string `yaml:"space"`
				}
				return sdk.NewServer(&sdk.Implementation{Name: "notes"}, nil), h.Config(&cfg)
			},
		},
	}
}

func TestHostSecretsAreScopedToDeclaredNames(t *testing.T) {
	store := secrets.NewMemory()
	_ = store.Set(plugins.SecretKey("notes", "api-key"), "tok")
	_ = store.Set(plugins.SecretKey("other", "api-key"), "not-yours")
	h := &host{plugin: plugins.Plugin{Plugin: notesPlugin()}, a: &App{Plugins: &plugins.Set{Secrets: store}}}

	if v, err := h.Secret("api-key"); err != nil || v != "tok" {
		t.Fatalf("declared secret: %q %v", v, err)
	}
	if _, err := h.Secret("password"); err == nil {
		t.Fatal("undeclared secret readable")
	}
	_ = store.Delete(plugins.SecretKey("notes", "api-key"))
	if _, err := h.Secret("api-key"); !errors.Is(err, mcp.ErrNeedsReauth) {
		t.Fatalf("missing secret should need re-auth, got %v", err)
	}
}

func loadWith(t *testing.T, yaml string, plugins ...pluginapi.Plugin) (*App, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := Load(path, plugins, secrets.NewMemory())
	if a != nil {
		withGraph(a)
	}
	return a, err
}

func TestConfigCannotShadowInProcessPlugin(t *testing.T) {
	a := ok(loadWith(t, "mcpServers:\n  notes:\n    url: https://x\n", notesPlugin()))(t)
	if ps := a.graph.config().Problems(); len(ps) != 1 || !strings.Contains(ps[0].What.String(), "clashes") {
		t.Fatalf("want a clash on the config, got %+v", ps)
	}
}

func TestAConfigFileWithAKeyThisVersionDoesntKnowStillLoads(t *testing.T) {
	a := ok(loadWith(t, "update:\n  auto: true\nsettings:\n  history.max-runs: 200\n", notesPlugin()))(t)
	if ps := a.graph.config().Problems(); len(ps) != 1 || !strings.Contains(ps[0].What.String(), "field update not found") {
		t.Fatalf("want the unknown key on the config, got %+v", ps)
	}
	if vals, err := a.settingsRead(); err != nil || vals.Int("history.max-runs") != 200 {
		t.Fatalf("the settings beside the unknown key: %d %v", vals.Int("history.max-runs"), err)
	}
	writeFile(t, a.Layout.Config(), "settings: [\n")
	if err := a.graph.reload(); err != nil {
		t.Fatal(err)
	}
	if vals, err := a.settingsRead(); err == nil || vals.Int("history.max-runs") != 10000 {
		t.Fatalf("an unreadable file's settings are their defaults, and say why: %d %v", vals.Int("history.max-runs"), err)
	}
}

func TestASettingWithABadValueFallsBackAndTheConfigAloneSaysSo(t *testing.T) {
	a := ok(loadWith(t, "settings:\n  history.max-runs: abc\n  history.retention-days: 5\n", notesPlugin()))(t)
	vals, err := a.settingsRead()
	if err == nil || vals.Int("history.max-runs") != 10000 || vals.Int("history.retention-days") != 5 {
		t.Fatalf("a bad value falls back to its default alone: %v %v %v", vals.Value("history.max-runs"), vals.Value("history.retention-days"), err)
	}
	if ps := a.graph.config().Problems(); len(ps) != 1 || !strings.Contains(ps[0].What.String(), "history.max-runs") {
		t.Fatalf("want the bad value on the config, got %+v", ps)
	}
	prune := a.graph.sensor(pruningHistory, Trigger{}, pruneHistory).hook.action()
	if err := prune(t.Context(), dispatch.Due{}, func(c Changes) error { return a.graph.loop.apply(c.Mutations...) }); err != nil {
		t.Fatalf("a sensor repeats the config's problem: %v", err)
	}
}

func TestRunReach(t *testing.T) {
	seen := map[string]string{}
	var mu sync.Mutex
	probe := func(name, next string) pluginapi.Plugin {
		return pluginapi.Plugin{Name: name, InProcess: &pluginapi.InProcess{HookSection: true, Serve: func(h pluginapi.Host) (*sdk.Server, error) {
			mu.Lock()
			seen[name] = h.Run().Folder
			mu.Unlock()
			s := sdk.NewServer(&sdk.Implementation{Name: name, Version: "1"}, nil)
			s.AddTool(&sdk.Tool{Name: name + "_t", InputSchema: map[string]any{"type": "object"}},
				func(ctx context.Context, _ *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
					if next != "" {
						cs, err := h.Connect(ctx, next)
						if err != nil {
							return nil, err
						}
						_ = cs.Close()
					}
					return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "ok"}}}, nil
				})
			return s, nil
		}}}
	}
	a, err := Load(filepath.Join(t.TempDir(), "config.yaml"), []pluginapi.Plugin{probe("outer", "inner"), probe("inner", "")}, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	withGraph(a)
	ctx := context.Background()
	cs, err := a.Connect("r", prompts.Prompt{}, "/the/folder", "")(ctx, "outer")
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	if _, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "outer_t"}); err != nil {
		t.Fatal(err)
	}
	if seen["outer"] != "/the/folder" || seen["inner"] != "" {
		t.Fatalf("run: %v (outer should see the run, inner shouldn't)", seen)
	}
}
