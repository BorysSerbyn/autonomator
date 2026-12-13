package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

const cliEnv = "AUTONO_TEST_AS_CLI"

var testSecrets = enginetest.Secrets

func loadTest(cfg string, plugins []pluginapi.Plugin) (*engine.App, error) {
	return engine.Load(cfg, plugins, testSecrets)
}

func TestMain(m *testing.M) {
	secretStore = func(string) secrets.Store { return testSecrets }
	useLoginPath = false
	tmp := func(prefix string) string {
		dir, err := os.MkdirTemp("", prefix)
		if err != nil {
			panic(err)
		}
		return dir
	}
	claudeDir := tmp("pt-claude-")
	_ = os.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	claudecode.Run = fakeClaude
	codexDir := tmp("pt-codex-")
	_ = os.Setenv("CODEX_HOME", codexDir)
	codex.RunCodex = fakeCodex
	fakeCLIDir := tmp("fake-clis-")
	for _, name := range []string{"claude", "codex", "ssh"} {
		file, script := name, "#!/bin/sh\necho 'tests never run "+name+"' >&2\nexit 1\n"
		if runtime.GOOS == "windows" {
			file, script = name+".cmd", "@echo tests never run "+name+" 1>&2\r\n@exit /b 1\r\n"
		}
		_ = os.WriteFile(filepath.Join(fakeCLIDir, file), []byte(script), 0o700)
	}
	_ = os.Setenv("PATH", fakeCLIDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	llm.SetVersionForTests(func(name string) (string, error) {
		switch name {
		case "claude":
			return claudecode.Protocols.Newest().Since().String(), nil
		case "codex":
			return codex.Protocols.Newest().Since().String(), nil
		}
		return "", errors.New("tests never run " + name)
	})
	codex.CodexLoginStatus = func(context.Context, string, codex.Protocol) (string, error) { return "", nil }
	browser.Open = func(string) error { return errors.New("tests don't open things") }
	browser.Reveal = func(string) error { return errors.New("tests don't open things") }
	engine.SchedulerLog = func(time.Time) (string, error) { return "", nil }
	engine.FindReleaseToken = func(context.Context, string, string) (string, []string) { return os.Getenv("GH_TOKEN"), nil }
	servedOS = func() string { return "linux" }
	product.ReleaseWeb, product.ReleaseAPI = "http://127.0.0.1:1", "http://127.0.0.1:1"
	if mode := os.Getenv(pluginEnv); mode != "" {
		servePluginFixture(mode)
		os.Exit(0)
	}
	if os.Getenv(foreignEnv) != "" {
		serveForeignHello()
		os.Exit(0)
	}
	if os.Getenv(cliEnv) == "1" {
		root := NewRoot(nil)
		root.SetArgs(os.Args[1:])
		if err := root.Execute(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	code := m.Run()
	for _, dir := range []string{claudeDir, codexDir, fakeCLIDir} {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}

func testServer(t *testing.T, readOnly bool) *autonomatorServer {
	t.Helper()
	exe := ok(os.Executable())(t)
	return &autonomatorServer{
		root: NewRoot(nil), exe: exe, env: []string{cliEnv + "=1"},
		configPath: filepath.Join(t.TempDir(), "config.yaml"), readOnly: readOnly,
	}
}

func mcpSession(t *testing.T, s *autonomatorServer, opts *sdk.ClientOptions, version string) *sdk.ClientSession {
	t.Helper()
	srv := ok(s.build())(t)
	ctx := context.Background()
	ct, st := sdk.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs := ok(sdk.NewClient(&sdk.Implementation{Name: "test"}, opts).Connect(ctx, ct, &sdk.ClientSessionOptions{ProtocolVersion: version}))(t)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func listTools(t *testing.T, cs *sdk.ClientSession) map[string]*sdk.Tool {
	t.Helper()
	m := map[string]*sdk.Tool{}
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		m[tool.Name] = tool
	}
	return m
}

func properties(tool *sdk.Tool) map[string]any {
	return tool.InputSchema.(map[string]any)["properties"].(map[string]any)
}

func TestMCPTools(t *testing.T) {
	tools := listTools(t, mcpSession(t, testServer(t, false), nil, ""))
	var runnables []string
	for name := range tools {
		if strings.HasPrefix(name, "routines_") || strings.HasPrefix(name, "hooks_") || slices.Contains([]string{"start", "run", "run_dry_run", "stop"}, name) {
			runnables = append(runnables, name)
		}
	}
	slices.Sort(runnables)
	as660 := []string{"hooks_catch_up", "hooks_catch_up_dry_run", "hooks_delete", "hooks_dismiss", "hooks_fire", "hooks_fire_dry_run", "hooks_list",
		"hooks_logs", "hooks_pause", "hooks_report", "hooks_report_dry_run", "hooks_resume", "hooks_show", "routines_backfill",
		"routines_backfill_dry_run", "routines_catch_up", "routines_catch_up_dry_run", "routines_check", "routines_create", "routines_delete",
		"routines_dismiss", "routines_list", "routines_logs", "routines_pause", "routines_report", "routines_report_dry_run", "routines_resume",
		"routines_show", "routines_update", "run", "run_dry_run", "start", "stop"}
	if !slices.Equal(runnables, as660) {
		t.Errorf("routines' and hooks' tools aren't 6.6.0's:\n%v\nwant\n%v", runnables, as660)
	}
	for _, name := range []string{"settings_set", "auth_login", "update_check", "mcp_call", "guide", "streams_list"} {
		if tools[name] == nil {
			t.Errorf("missing tool %s", name)
		}
	}
	for _, name := range []string{"daemon", "mcp_serve", "help", "completion", "streams_add", "streams_trust"} {
		if tools[name] != nil {
			t.Errorf("%s is served over MCP", name)
		}
	}
	for name, ro := range map[string]bool{"routines_list": true, "run_dry_run": true, "run": false, "routines_delete": false} {
		if a := tools[name].Annotations; a.ReadOnlyHint != ro || (!ro && (a.DestructiveHint == nil || !*a.DestructiveHint)) {
			t.Errorf("%s: %+v", name, a)
		}
	}
	for tool, arg := range map[string]string{"routines_create": "from", "hooks_fire": "event", "status": "watch", "run_dry_run": "dry_run"} {
		if _, ok := properties(tools[tool])[arg]; ok {
			t.Errorf("%s takes %s over MCP", tool, arg)
		}
	}
	if _, ok := properties(tools["hooks_fire"])["event_json"]; !ok {
		t.Error("hooks_fire takes no sample event over MCP")
	}
	for name, tool := range listTools(t, mcpSession(t, testServer(t, true), nil, "")) {
		if !tool.Annotations.ReadOnlyHint || name == "run_dry_run" {
			t.Errorf("the read-only server serves %s", name)
		}
	}
}

func TestServeEndToEnd(t *testing.T) {
	s := testServer(t, false)
	withNotesServer(t, s.configPath)
	cs := mcpSession(t, s, nil, "")
	call := func(name string, args map[string]any) *sdk.CallToolResult {
		t.Helper()
		res := ok(cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args}))(t)
		return res
	}
	src := "---\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.servers: [notes]\nautonomator.schedule: \"0 9 * * 1-5\"\n---\nSay hi. {{> memories}}\n"
	if res := call("routines_create", map[string]any{"routine": "hello", "source": src}); res.IsError {
		t.Fatalf("create: %s", resultText(res))
	}
	if res := call("routines_create", map[string]any{"routine": "x", "from": "/etc/hosts"}); !res.IsError {
		t.Fatal("an unknown argument was taken")
	}
	var rows []engine.HookView
	if err := json.Unmarshal([]byte(call("routines_list", nil).Content[0].(*sdk.TextContent).Text), &rows); err != nil || len(rows) != 1 || rows[0].Name != "hello" || rows[0].Enabled {
		t.Fatalf("created routine should be listed, disabled: %+v %v", rows, err)
	}
	call("plugins_add", map[string]any{"name": "acme", "url": "http://127.0.0.1:1/mcp", "auth": "headers", "header": []any{"Authorization=Bearer sk-hidden"}})
	log, err := os.ReadFile(engine.LayoutOf(s.configPath).MCPChanges())
	if err != nil || strings.Count(string(log), "\n") != 2 || !strings.Contains(string(log), `"tool":"routines_create"`) || strings.Contains(string(log), "sk-hidden") {
		t.Fatalf("change log (a create and a plugin, its header redacted, no reads): %s %v", log, err)
	}
}

func resultText(res *sdk.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text + "\n")
		}
	}
	return b.String()
}

func TestMCPLogin(t *testing.T) {
	for _, version := range []string{"", "2025-11-25"} {
		for _, decline := range []bool{false, true} {
			name := fmt.Sprintf("protocol %q decline %v", version, decline)
			_ = testSecrets.Delete(api.AnthropicKey)
			shown := 0
			cs := mcpSession(t, testServer(t, false), &sdk.ClientOptions{
				Capabilities: &sdk.ClientCapabilities{Elicitation: &sdk.ElicitationCapabilities{URL: &sdk.URLElicitationCapabilities{}}},
				ElicitationHandler: func(_ context.Context, req *sdk.ElicitRequest) (*sdk.ElicitResult, error) {
					shown++
					if decline {
						return &sdk.ElicitResult{Action: "decline"}, nil
					}
					go func() { _, _ = http.PostForm(req.Params.URL, url.Values{"value": {"sk-test"}}) }()
					return &sdk.ElicitResult{Action: "accept"}, nil
				},
			}, version)
			res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "auth_login", Arguments: map[string]any{"server": "api"}})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			got, _ := testSecrets.Get(api.AnthropicKey)
			switch {
			case shown != 1:
				t.Errorf("%s: page shown %d times", name, shown)
			case decline && (!res.IsError || got != ""):
				t.Errorf("%s: declining should fail and store nothing: %s", name, resultText(res))
			case !decline && (res.IsError || got != "sk-test"):
				t.Errorf("%s: key not stored (%q): %s", name, got, resultText(res))
			case strings.Contains(resultText(res), "sk-test"):
				t.Errorf("%s: the secret reached the result", name)
			}
		}
	}
	swap(t, &product.Server, func() bool { return true })
	cs := mcpSession(t, testServer(t, false), &sdk.ClientOptions{
		Capabilities: &sdk.ClientCapabilities{Elicitation: &sdk.ElicitationCapabilities{URL: &sdk.URLElicitationCapabilities{}}},
		ElicitationHandler: func(context.Context, *sdk.ElicitRequest) (*sdk.ElicitResult, error) {
			t.Error("a server showed a sign-in page")
			return &sdk.ElicitResult{Action: "decline"}, nil
		},
	}, "")
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "auth_login", Arguments: map[string]any{"server": "api"}})
	if err != nil || !res.IsError || !strings.Contains(resultText(res), "auth login api` in the server's terminal") {
		t.Errorf("auth_login on a server: %v %s", err, resultText(res))
	}
}

func TestPluginConnectsToTheApp(t *testing.T) {
	t.Setenv(cliEnv, "1")
	type seen struct {
		tools []string
		runs  string
		err   error
	}
	got := make(chan seen, 1)
	probe := pluginapi.Plugin{Name: "probe", InProcess: &pluginapi.InProcess{Serve: func(h pluginapi.Host) (*sdk.Server, error) {
		var s seen
		defer func() { got <- s }()
		ctx := context.Background()
		app, err := h.ConnectApp(ctx)
		if s.err = err; err != nil {
			return sdk.NewServer(&sdk.Implementation{Name: "probe"}, nil), nil
		}
		defer func() { _ = app.Close() }()
		for tool, err := range app.Tools(ctx, nil) {
			if err == nil {
				s.tools = append(s.tools, tool.Name)
			}
		}
		res, err := app.CallTool(ctx, &sdk.CallToolParams{Name: "runs", Arguments: map[string]any{"limit": 0}})
		if err == nil {
			s.runs = pluginapi.ResultText(res)
		}
		return sdk.NewServer(&sdk.Implementation{Name: "probe"}, nil), nil
	}}}
	a := ok(loadTest(filepath.Join(t.TempDir(), "config.yaml"), []pluginapi.Plugin{probe}))(t)
	s := ok(a.Plugins.Connect(context.Background(), "probe"))(t)
	_ = s.Close()
	r := <-got
	if r.err != nil || !slices.Contains(r.tools, "routines_list") || slices.Contains(r.tools, "run") || !strings.Contains(r.runs, `"runs": []`) {
		t.Fatalf("the app's read-only server: %+v", r)
	}
}
