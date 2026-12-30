package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/plugins"
)

const (
	pluginEnv     = "AUTONO_TEST_AS_PLUGIN"
	pluginMarkEnv = "AUTONO_TEST_PLUGIN_MARK"
)

func servePluginFixture(mode string) {
	if mark := os.Getenv(pluginMarkEnv); mark != "" {
		_ = os.WriteFile(mark, nil, 0o600)
	}
	srv := sdk.NewServer(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
	noop := func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "ok"}}}, nil
	}
	schema := map[string]any{"type": "object", "properties": map[string]any{"project": map[string]any{"type": "string"}}}
	if mode != "empty" {
		srv.AddTool(&sdk.Tool{Name: "read_thing", InputSchema: schema, Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}}, noop)
		ann := &sdk.ToolAnnotations{}
		if mode == "unannotated" {
			ann = nil
		}
		srv.AddTool(&sdk.Tool{Name: "write_thing", InputSchema: schema, Annotations: ann}, noop)
	}
	_ = srv.Run(context.Background(), &sdk.StdioTransport{})
}

func pluginFolder(t *testing.T, mode string) string {
	t.Helper()
	exe := ok(os.Executable())(t)
	dir := t.TempDir()
	manifest := fmt.Sprintf("description: a %s fixture\ncommand: %s\nargs: [server.py]\nenv:\n  %s: %s\n", mode, exe, pluginEnv, mode)
	must(t, os.WriteFile(filepath.Join(dir, plugins.File), []byte(manifest), 0o600))
	_ = os.WriteFile(filepath.Join(dir, "server.py"), []byte("fixture"), 0o600)
	return dir
}

func TestPluginFolderTrial(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	installed := filepath.Join(filepath.Dir(cfg), "plugins", "fx")
	enginetest.Daemon(t, cfg)
	for _, mode := range []string{"unannotated", "empty"} {
		cliFails(t, cfg, "nothing added", "plugins", "add", "fx", "--dir", pluginFolder(t, mode))
	}
	if entries, _ := os.ReadDir(filepath.Dir(installed)); len(entries) != 0 {
		t.Fatalf("a rejected plugin left %v", entries)
	}
	cliSays(t, cfg, "1 read-only, 1 write", "plugins", "add", "fx", "--dir", pluginFolder(t, "good"))
	cliFails(t, cfg, "", "plugins", "add", "fx", "--replace", "--dir", pluginFolder(t, "empty"))
	cliSays(t, cfg, "ok    fx", "plugins", "check", "fx")
	exe, _ := os.Executable()
	cliSays(t, cfg, "warning: tools without annotations: write_thing", "plugins", "add", "ext", "--command", exe, "--env", pluginEnv+"=unannotated")
	mustCLI(t, cfg, "plugins", "remove", "fx")
	if _, err := os.Stat(installed); !os.IsNotExist(err) {
		t.Fatal("remove left the folder")
	}
}

func TestPluginPathsStayInside(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	cliFails(t, cfg, "absolute path", "plugins", "add", "rel", "--command", "./server")
	escape := pluginFolder(t, "good")
	_ = os.WriteFile(filepath.Join(escape, plugins.File), []byte("command: ../outside\n"), 0o600)
	cliFails(t, cfg, "outside the folder", "plugins", "add", "esc", "--dir", escape)
	linked := pluginFolder(t, "good")
	_ = os.Symlink("/etc/hosts", filepath.Join(linked, "hosts"))
	cliFails(t, cfg, "points outside", "plugins", "add", "lnk", "--dir", linked)
}

func TestRoutineToolsChecked(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.AddProvider(t, cfg, "claude-code", nil)
	enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "plugins", "add", "fx", "--dir", pluginFolder(t, "good"))
	file := filepath.Join(filepath.Dir(cfg), "routines", "r.prompt")
	src := func(server, tool, writes string) string {
		return "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: It did it., nothingToDo: [], writes: [" + writes + "]}\nautonomator.servers: [" + server + "]\ntools: [" + tool + "]\n---\nGo. {{> memories}}\n"
	}
	for want, source := range map[string]string{
		"prompt lists tools no connected server offers: missing_thing": src("fx", "missing_thing", ""),
		"uses nope, which no installed plugin or server provides":      src("nope", "x", ""),
	} {
		cliFails(t, cfg, want, "routines", "create", "r", "--source", source)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("a refused routine was written")
	}
	if out, err := cli(t, cfg, "routines", "create", "r", "--source", src("fx", "read_thing", "")); err != nil || strings.Contains(out, "warning") {
		t.Fatalf("a real tool: %v\n%s", err, out)
	}
	_, _ = cli(t, cfg, "routines", "create", "w", "--source", src("fx", "read_thing", "read_thing"))
	cliFails(t, cfg, "read_thing isn't a write tool", "routines", "check", "w")
	before, _ := os.ReadFile(file)
	cliFails(t, cfg, "missing_thing", "routines", "update", "r", "--source", src("fx", "read_thing, missing_thing", ""))
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Error("a refused update changed the routine")
	}
	other := filepath.Join(t.TempDir(), "config.yaml")
	withNotesServer(t, other)
	enginetest.Daemon(t, other)
	cliSays(t, other, "warning: n's tools weren't checked", "routines", "create", "n", "--source", src("notes", "list_notes", ""))
}

func TestAPluginsToolsAreItsStateAndAnAutomationJudgesItsAllowlistByThem(t *testing.T) {
	cfg := enginetest.Fixture(t, nil, nil).Layout.Config()
	stop := enginetest.Daemon(t, cfg)
	mustCLI(t, cfg, "plugins", "add", "fx", "--dir", pluginFolder(t, "good"))
	mustCLI(t, cfg, "routines", "create", "r", "--source", "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.servers: [fx]\ntools: [read_thing]\n---\nGo. {{> memories}}\n")
	stop()
	file := pluginFile(cfg, "fx")
	good := ok(os.ReadFile(file))(t)
	must(t, os.WriteFile(file, []byte(strings.Replace(string(good), pluginEnv+": good", pluginEnv+": empty", 1)), 0o600))
	enginetest.Daemon(t, cfg)
	cliFails(t, cfg, "isn't trusted", "plugins", "check", "fx")
	mustCLI(t, cfg, "plugins", "trust", "fx", "--yes")
	cliFails(t, cfg, "the plugin fx's tools are broken: it offers no tools", "plugins", "check", "fx")
	cliFails(t, cfg, "r: prompt lists tools no connected server offers: read_thing", "routines", "check", "r", "--json")
	must(t, os.WriteFile(file, good, 0o600))
	mustCLI(t, cfg, "plugins", "trust", "fx", "--yes")
	pluginsCheckSays(t, cfg, "ok    fx (2 tools: 1 read-only, 1 write)")
	mustCLI(t, cfg, "routines", "check", "r")
	exe := ok(os.Executable())(t)
	must(t, os.WriteFile(file, []byte(strings.Replace(string(good), exe, exe+"-gone", 1)), 0o600))
	mustCLI(t, cfg, "plugins", "trust", "fx", "--yes")
	pluginsCheckSays(t, cfg, "can't be reached")
	cliFails(t, cfg, "r's tools weren't checked: the tools of fx weren't read", "routines", "check", "r", "--json")
	must(t, os.WriteFile(file, good, 0o600))
	mustCLI(t, cfg, "plugins", "trust", "fx", "--yes")
	pluginsCheckSays(t, cfg, "ok    fx")
	mustCLI(t, cfg, "routines", "check", "r")
}

func TestAPluginPutInByHandRunsOnlyOnceTrusted(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	enginetest.Daemon(t, cfg)
	from, mark, folder := pluginFolder(t, "good"), filepath.Join(t.TempDir(), "started"), filepath.Dir(pluginFile(cfg, "fx"))
	manifest := string(ok(os.ReadFile(filepath.Join(from, plugins.File)))(t)) + "  " + pluginMarkEnv + ": " + mark + "\n"
	must(t, os.WriteFile(filepath.Join(from, plugins.File), []byte(manifest), 0o600))
	must(t, os.CopyFS(folder, os.DirFS(from)))
	must(t, os.MkdirAll(filepath.Dir(pluginFile(cfg, "bad")), 0o700))
	must(t, os.WriteFile(pluginFile(cfg, "bad"), []byte("comand: x\n"), 0o600))
	started := func() bool { _, err := os.Stat(mark); return err == nil }

	pluginsCheckSays(t, cfg, "isn't trusted")
	cliSays(t, cfg, "server.py", "plugins", "trust", "fx", "--check")
	if started() {
		t.Fatal("started before it was trusted")
	}
	mustCLI(t, cfg, "plugins", "trust", "fx", "--yes")
	pluginsCheckSays(t, cfg, "ok    fx")
	if !started() {
		t.Fatal("not started once trusted")
	}
	cliFails(t, cfg, "comand", "plugins", "check", "bad")
	cliFails(t, cfg, "comand", "mcp", "tools", "bad")
	cliFails(t, cfg, `no automation "fx"`, "automations", "show", "fx")

	must(t, os.WriteFile(filepath.Join(folder, "server.py"), []byte("another"), 0o600))
	must(t, os.Remove(mark))
	pluginsCheckSays(t, cfg, "isn't trusted")
	if started() {
		t.Fatal("started with another file than the one trusted")
	}
	must(t, os.RemoveAll(folder))
	pluginsCheckSays(t, cfg, "isn't installed")
}

func pluginsCheckSays(t *testing.T, cfg, want string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		out, _ := cli(t, cfg, "plugins", "check", "fx")
		if strings.Contains(out, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("plugins check fx: want %q, got\n%s", want, out)
		}
	}
}
