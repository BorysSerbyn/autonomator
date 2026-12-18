package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/cli/internal/browser"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/watch"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const cliEnv = "AUTONO_TEST_AS_CLI"

var testSecrets = enginetest.Secrets

func loadTest(cfg string, plugins []pluginapi.Plugin) (*engine.App, error) {
	return engine.Load(cfg, plugins, testSecrets)
}

func TestMain(m *testing.M) {
	secretStore = func(string) secrets.Store { return testSecrets }
	useLoginPath = false
	claudecode.Run = fakeClaude
	codex.RunCodex = fakeCodex
	made := testDirs()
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
	engine.DaemonLog = func(time.Time) (string, error) { return "", nil }
	engine.FindReleaseToken = func(context.Context, string, string) (string, []string) { return os.Getenv("GH_TOKEN"), nil }
	servedOS = func() string { return "linux" }
	product.ReleaseWeb, product.ReleaseAPI = "http://127.0.0.1:1", "http://127.0.0.1:1"
	if mode := os.Getenv(pluginEnv); mode != "" {
		servePluginFixture(mode)
		os.Exit(0)
	}
	if os.Getenv(engine.PermissionsProbeEnv) != "" {
		printPermissionsProbe()
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == engine.WatchCommand {
		_ = watch.Print(context.Background(), os.Stdout, os.Args[2:], 100*time.Millisecond)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == engine.WakesCommand {
		ctx, _ := signal.NotifyContext(context.Background(), syscall.SIGTERM)
		_ = engine.PrintWakes(ctx, os.Stdout)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == engine.FollowCommand {
		followForTests()
	}
	if os.Getenv(foreignEnv) != "" {
		serveForeignHello()
		os.Exit(0)
	}
	if os.Getenv(cliEnv) == "1" || slices.Contains(os.Args, "--"+engine.EventsFlag) {
		ctx, _ := signal.NotifyContext(context.Background(), syscall.SIGTERM)
		root := NewRoot(nil)
		root.SetContext(ctx)
		root.SetArgs(os.Args[1:])
		if err := root.Execute(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	releases := httptest.NewServer(aRelease())
	product.ReleaseWeb = releases.URL
	code := m.Run()
	releases.Close()
	for _, dir := range made {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}

func testDirs() []string {
	if strings.HasPrefix(filepath.Base(os.Getenv("CLAUDE_CONFIG_DIR")), "pt-claude-") {
		return nil
	}
	tmp := func(prefix string) string {
		dir, err := os.MkdirTemp("", prefix)
		if err != nil {
			panic(err)
		}
		return dir
	}
	claudeDir, codexDir, fakeCLIDir := tmp("pt-claude-"), tmp("pt-codex-"), tmp("fake-clis-")
	_ = os.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	_ = os.Setenv("CODEX_HOME", codexDir)
	for _, name := range []string{"claude", "codex", "ssh"} {
		file, script := name, "#!/bin/sh\necho 'tests never run "+name+"' >&2\nexit 1\n"
		if runtime.GOOS == "windows" {
			file, script = name+".cmd", "@echo tests never run "+name+" 1>&2\r\n@exit /b 1\r\n"
		}
		_ = os.WriteFile(filepath.Join(fakeCLIDir, file), []byte(script), 0o700)
	}
	_ = os.Setenv("PATH", fakeCLIDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	loginShell := filepath.Join(fakeCLIDir, "login-shell")
	_ = os.WriteFile(loginShell, []byte("#!/bin/sh\nexec /bin/sh -c \"$2\"\n"), 0o700)
	_ = os.Setenv("SHELL", loginShell)
	return []string{claudeDir, codexDir, fakeCLIDir}
}

func aRelease() http.Handler {
	asset, _ := enginetest.AssetName("0.0.0")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			http.Redirect(w, r, strings.TrimSuffix(r.URL.Path, "latest")+"tag/v0.0.0", http.StatusFound)
		case strings.HasSuffix(r.URL.Path, "/SHA256SUMS"):
			_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  " + asset + "\n"))
		default:
			http.NotFound(w, r)
		}
	})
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
	for _, name := range []string{"automations_list", "automations_create", "automations_fire", "automations_check", "settings_set", "auth_login",
		"update_check", "mcp_call", "guide", "streams_list"} {
		if tools[name] == nil {
			t.Errorf("missing tool %s", name)
		}
	}
	for _, name := range []string{"daemon", "mcp_serve", "help", "completion", "streams_add", "streams_trust", "automations_trust",
		"routines_trust", "hooks_add", "hooks_create", "hooks_trust", "watchers_add"} {
		if tools[name] != nil {
			t.Errorf("%s is served over MCP", name)
		}
	}
	for name, ro := range map[string]bool{"automations_list": true, "routines_list": true, "run_dry_run": true, "run": false, "automations_delete": false} {
		if a := tools[name].Annotations; a.ReadOnlyHint != ro || (!ro && (a.DestructiveHint == nil || !*a.DestructiveHint)) {
			t.Errorf("%s: %+v", name, a)
		}
	}
	for _, hidden := range [][2]string{{"routines_create", "from"}, {"routines_update", "from"}, {"automations_create", "kind"}, {"automations_fire", "event"}, {"status", "watch"}, {"run_dry_run", "dry_run"},
		{"run", "extra"}, {"run_dry_run", "extra"}, {"start", "extra"}, {"automations_fire_dry_run", "extra"}} {
		if _, ok := properties(tools[hidden[0]])[hidden[1]]; ok {
			t.Errorf("%s takes %s over MCP", hidden[0], hidden[1])
		}
	}
	for _, tool := range []string{"automations_create", "automations_update"} {
		if _, ok := properties(tools[tool])["from"]; !ok {
			t.Errorf("%s doesn't take from over MCP", tool)
		}
	}
	for name, tool := range listTools(t, mcpSession(t, testServer(t, true), nil, "")) {
		if !tool.Annotations.ReadOnlyHint || name == "run_dry_run" {
			t.Errorf("the read-only server serves %s", name)
		}
	}
}

func TestMCPServesEvery660ToolWithItsArguments(t *testing.T) {
	var was map[string]map[string][]string
	if err := json.Unmarshal(ok(os.ReadFile(filepath.Join("testdata", "mcp-tools-6.6.0.json")))(t), &was); err != nil {
		t.Fatal(err)
	}
	retired := map[string][]string{"notifications_list": {"before"}}
	for mode, readOnly := range map[string]bool{"normal": false, "readonly": true} {
		tools := listTools(t, mcpSession(t, testServer(t, readOnly), nil, ""))
		for name, args := range was[mode] {
			args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return slices.Contains(retired[name], a) })
			tool := tools[name]
			if tool == nil {
				t.Errorf("%s: 6.6.0's %s isn't served", mode, name)
				continue
			}
			got := properties(tool)
			for _, arg := range args {
				if _, ok := got[arg]; !ok {
					t.Errorf("%s: %s no longer takes 6.6.0's %s", mode, name, arg)
				}
			}
		}
	}
}

func TestServeEndToEnd(t *testing.T) {
	s := testServer(t, false)
	withNotesServer(t, s.configPath)
	enginetest.Daemon(t, s.configPath)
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
	var rows []views.HookView
	if err := json.Unmarshal([]byte(call("routines_list", nil).Content[0].(*sdk.TextContent).Text), &rows); err != nil || len(rows) != 1 || rows[0].Name != "hello" || rows[0].Enabled {
		t.Fatalf("created routine should be listed, disabled: %+v %v", rows, err)
	}
	onEvents := "---\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.servers: [notes]\non: {stream: inbox}\n---\nSay hi.\n"
	if res := call("automations_create", map[string]any{"automation": "greet", "source": onEvents}); res.IsError {
		t.Fatalf("a prompt on events from its text: %s", resultText(res))
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prog"), []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "automation.yaml"), []byte("executable: ./prog\nwrites: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := call("automations_create", map[string]any{"automation": "tidy", "from": filepath.Join(dir, "automation.yaml")}); res.IsError {
		t.Fatalf("a program from its path: %s", resultText(res))
	}
	if err := json.Unmarshal([]byte(call("automations_list", nil).Content[0].(*sdk.TextContent).Text), &rows); err != nil || len(rows) != 3 {
		t.Fatalf("three added: %+v %v", rows, err)
	}
	for _, r := range rows {
		if r.Enabled || r.Trusted {
			t.Errorf("%s was added on or trusted: %+v", r.Name, r)
		}
	}
	call("plugins_add", map[string]any{"name": "acme", "url": "http://127.0.0.1:1/mcp", "auth": "headers", "header": []any{"Authorization=Bearer sk-hidden"}})
	log, err := os.ReadFile(engine.LayoutOf(s.configPath).MCPChanges())
	if err != nil || strings.Count(string(log), "\n") != 4 || !strings.Contains(string(log), `"tool":"routines_create"`) || !strings.Contains(string(log), `"tool":"automations_create"`) || strings.Contains(string(log), "sk-hidden") {
		t.Fatalf("change log (three creates and a plugin, its header redacted, no reads): %s %v", log, err)
	}
}

func TestAServerWhoseBinaryWasReplacedAsksToBeReconnected(t *testing.T) {
	s := testServer(t, false)
	link := filepath.Join(t.TempDir(), "cli")
	if err := os.Symlink(s.exe, link); err != nil {
		t.Fatal(err)
	}
	s.exe, s.binary = link, binaryOf(link)
	cs := mcpSession(t, s, nil, "")
	call := func() *sdk.CallToolResult {
		t.Helper()
		return ok(cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "version"}))(t)
	}
	if res := call(); res.IsError {
		t.Fatalf("before an update: %s", resultText(res))
	}
	other := filepath.Join(t.TempDir(), "updated")
	if err := os.WriteFile(other, []byte("#!/bin/sh\necho updated\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	if res := call(); !res.IsError || !strings.Contains(resultText(res), "reconnect") {
		t.Fatalf("after an update the old server still served: %s", resultText(res))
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

func TestASignInStartedBeforeAnUpdateFinishes(t *testing.T) {
	_ = testSecrets.Delete(api.AnthropicKey)
	s := testServer(t, false)
	link := filepath.Join(t.TempDir(), "cli")
	if err := os.Symlink(s.exe, link); err != nil {
		t.Fatal(err)
	}
	s.exe, s.binary = link, binaryOf(link)
	other := filepath.Join(t.TempDir(), "updated")
	if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cs := mcpSession(t, s, &sdk.ClientOptions{
		Capabilities: &sdk.ClientCapabilities{Elicitation: &sdk.ElicitationCapabilities{URL: &sdk.URLElicitationCapabilities{}}},
		ElicitationHandler: func(_ context.Context, req *sdk.ElicitRequest) (*sdk.ElicitResult, error) {
			if err := os.Remove(link); err != nil {
				return nil, err
			}
			if err := os.Symlink(other, link); err != nil {
				return nil, err
			}
			go func() { _, _ = http.PostForm(req.Params.URL, url.Values{"value": {"sk-test"}}) }()
			return &sdk.ElicitResult{Action: "accept"}, nil
		},
	}, "")
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "auth_login", Arguments: map[string]any{"server": "api"}})
	if got, _ := testSecrets.Get(api.AnthropicKey); err != nil || res.IsError || got != "sk-test" {
		t.Fatalf("the sign-in was cut off by the update (%q): %v %s", got, err, resultText(res))
	}
	res, err = cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "version"})
	if err != nil || !res.IsError || !strings.Contains(resultText(res), "reconnect") {
		t.Fatalf("a new call after the update was served: %v %s", err, resultText(res))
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

const osAnswersEnv = "PA_TEST_PERMISSIONS"

func osAnswers(t *testing.T, found map[string]permissions.Status) {
	raw, err := json.Marshal(found)
	must(t, err)
	t.Setenv(osAnswersEnv, string(raw))
}

func printPermissionsProbe() {
	var found map[string]permissions.Status
	if json.Unmarshal([]byte(os.Getenv(osAnswersEnv)), &found) != nil {
		_ = engine.PrintPermissionsProbe(os.Stdout)
		return
	}
	for _, name := range permissions.Names() {
		if _, ok := found[name]; !ok {
			found[name] = permissions.Unsupported
		}
	}
	_ = json.NewEncoder(os.Stdout).Encode(found)
}
