package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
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
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/codex"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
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

func testServer(t *testing.T) *autonomatorServer {
	t.Helper()
	exe := ok(os.Executable())(t)
	return &autonomatorServer{
		root: NewRoot(nil), exe: exe, env: []string{cliEnv + "=1"},
		configPath: filepath.Join(t.TempDir(), "config.yaml"),
	}
}

func mcpSession(t *testing.T, s *autonomatorServer, readOnly bool) *sdk.ClientSession {
	t.Helper()
	ctx := context.Background()
	ct, st := sdk.NewInMemoryTransports()
	if _, err := s.build(readOnly).Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs := ok(sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil))(t)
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
	tools := listTools(t, mcpSession(t, testServer(t), false))
	readOnly := []string{"automations_list", "automations_show", "guide", "mcp_tools", "plugins_list", "runs", "runs_show", "status"}
	changing := []string{"automations_create", "automations_delete", "automations_fire", "automations_update", "run", "stop"}
	if got, want := slices.Sorted(maps.Keys(tools)), slices.Sorted(slices.Values(slices.Concat(readOnly, changing))); !slices.Equal(got, want) {
		t.Errorf("tools:\n got %v\nwant %v", got, want)
	}
	for _, name := range readOnly {
		if a := tools[name].Annotations; a == nil || !a.ReadOnlyHint {
			t.Errorf("%s isn't read-only: %+v", name, a)
		}
	}
	for _, name := range changing {
		if tools[name].Annotations != nil {
			t.Errorf("%s says more than the defaults (destructive, open-world): %+v", name, tools[name].Annotations)
		}
	}
	for _, arg := range [][2]string{{"run", "dry_run"}, {"automations_fire", "dry_run"}, {"automations_fire", "event_json"}, {"automations_create", "from"}, {"status", "json"}} {
		if _, ok := properties(tools[arg[0]])[arg[1]]; !ok {
			t.Errorf("%s doesn't take %s", arg[0], arg[1])
		}
	}
	for _, arg := range [][2]string{{"run", "extra"}, {"automations_fire", "extra"}, {"automations_fire", "event"}, {"automations_fire", "detach"},
		{"automations_create", "kind"}, {"status", "watch"}, {"automations_list", "local"}, {"automations_list", "remote"}} {
		if _, ok := properties(tools[arg[0]])[arg[1]]; ok {
			t.Errorf("%s takes %s", arg[0], arg[1])
		}
	}
	for name, tool := range tools {
		if strings.Contains(tool.Description, "\n") || len(tool.Description) > 120 {
			t.Errorf("%s: its description is longer than a line of 120 characters: %q", name, tool.Description)
		}
	}
	if got := slices.Sorted(maps.Keys(listTools(t, mcpSession(t, testServer(t), true)))); !slices.Equal(got, readOnly) {
		t.Errorf("the read-only server serves %v", got)
	}
	for _, name := range regexp.MustCompile(`\b[a-z]+_[a-z_]+\b`).FindAllString(mcpInstructions, -1) {
		if _, isArg := properties(tools["run"])[name]; tools[name] == nil && !isArg {
			t.Errorf("the instructions name %s, which isn't a tool", name)
		}
	}
	if len(mcpInstructions) > 4096 {
		t.Errorf("the instructions are %d characters, past the 4,096 Claude Code keeps", len(mcpInstructions))
	}
}

func TestMCPToolsFitTheirBudget(t *testing.T) {
	const budget = 8750
	cs := mcpSession(t, testServer(t), false)
	size := len(cs.InitializeResult().Instructions)
	var sizes []string
	for _, tool := range listTools(t, cs) {
		b := ok(json.Marshal(tool))(t)
		size += len(b)
		sizes = append(sizes, fmt.Sprintf("%6d %s", len(b), tool.Name))
	}
	if size > budget {
		slices.Sort(sizes)
		slices.Reverse(sizes)
		t.Errorf("the tool list and instructions are %d bytes, over the budget of %d; the largest:\n%s", size, budget, strings.Join(sizes[:5], "\n"))
	}
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func httpSession(t *testing.T, url, authorization string) *sdk.ClientSession {
	t.Helper()
	cs := ok(sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: bearer(authorization)}}, nil))(t)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func servedEndpoint(t *testing.T, s *autonomatorServer) (e mcp.Endpoint, authorization string, stop func()) {
	t.Helper()
	stop = enginetest.RunDaemon(t, enginetest.Load(t, s.configPath), servingMCP(s))
	var header map[string]string
	must(t, json.Unmarshal([]byte(mustCLI(t, s.configPath, "mcp", "token")), &header))
	return ok(mcp.ReadEndpoint(engine.LayoutOf(s.configPath).MCPEndpoint()))(t), header["Authorization"], stop
}

func TestServeEndToEnd(t *testing.T) {
	s := testServer(t)
	withNotesServer(t, s.configPath)
	if _, err := cli(t, s.configPath, "mcp", "token"); err == nil {
		t.Fatal("a token before the daemon ever served MCP")
	}
	e, authorization, stop := servedEndpoint(t, s)
	if res, err := http.Post(e.URL, "application/json", strings.NewReader("{}")); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a request without the token: %v %v", res, err)
	}
	if tools := listTools(t, httpSession(t, e.URL+mcp.ReadOnlyPath, authorization)); tools["run"] != nil || tools["runs"] == nil {
		t.Errorf("the read-only path serves %v", slices.Sorted(maps.Keys(tools)))
	}
	dir := t.TempDir()
	cs := httpSession(t, e.URL, authorization)
	call := func(name string, args map[string]any) *sdk.CallToolResult {
		t.Helper()
		return ok(cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args}))(t)
	}
	src := "---\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.servers: [notes]\nautonomator.schedule: \"0 9 * * 1-5\"\n---\nSay hi. {{> memories}}\n"
	if res := call("automations_create", map[string]any{"automation": "hello", "source": src}); res.IsError {
		t.Fatalf("create: %s", resultText(res))
	}
	if res := call("automations_create", map[string]any{"automation": "x", "kind": "llm"}); !res.IsError {
		t.Fatal("an unknown argument was taken")
	}
	onEvents := "---\nautonomator.outcome: {done: It did it., nothingToDo: []}\nautonomator.servers: [notes]\non: {stream: inbox}\n---\nSay hi.\n"
	if res := call("automations_create", map[string]any{"automation": "greet", "source": onEvents}); res.IsError {
		t.Fatalf("a prompt on events from its text: %s", resultText(res))
	}
	started := filepath.Join(dir, "started")
	program := func(name, script string) {
		t.Helper()
		must(t, os.WriteFile(filepath.Join(dir, "prog"), []byte("#!/bin/sh\n"+script), 0o755))
		must(t, os.WriteFile(filepath.Join(dir, "automation.yaml"), []byte("executable: ./prog\nwrites: false\n"), 0o600))
		if res := call("automations_create", map[string]any{"automation": name, "from": filepath.Join(dir, "automation.yaml")}); res.IsError {
			t.Fatalf("a program from its path: %s", resultText(res))
		}
	}
	program("tidy", "echo hi\n")
	program("wait", "touch "+started+"\nsleep 30\n")
	if text := resultText(call("automations_list", nil)); !strings.Contains(text, "NAME") || !strings.Contains(text, "tidy") {
		t.Fatalf("a list answers as a terminal shows it: %s", text)
	}
	var rows []views.HookView
	if err := json.Unmarshal([]byte(resultText(call("automations_list", map[string]any{"json": true}))), &rows); err != nil || len(rows) != 4 {
		t.Fatalf("four added, with json: %+v %v", rows, err)
	}
	for _, r := range rows {
		if r.Enabled || r.Trusted {
			t.Errorf("%s was added on or trusted: %+v", r.Name, r)
		}
	}
	if res := call("run", map[string]any{"routine": "tidy", "dry_run": true}); !res.IsError || !strings.Contains(resultText(res), "trust") {
		t.Errorf("an untrusted program's dry run fails, saying why: %s", resultText(res))
	}
	mustCLI(t, s.configPath, "automations", "trust", "tidy", "--yes")
	mustCLI(t, s.configPath, "automations", "trust", "wait", "--yes")
	if text := resultText(call("run", map[string]any{"routine": "tidy"})); !strings.Contains(text, "hi\n") || !strings.Contains(text, "Run tidy/") {
		t.Errorf("a program's run answers with its output and its run's ID: %s", text)
	}
	if res := call("automations_delete", map[string]any{"automation": "greet"}); res.IsError {
		t.Fatalf("delete: %s", resultText(res))
	}
	log, err := os.ReadFile(engine.LayoutOf(s.configPath).MCPChanges())
	if err != nil || strings.Count(string(log), "\n") != 7 || !strings.Contains(string(log), `"tool":"automations_delete"`) || !strings.Contains(string(log), `"ok":false`) {
		t.Fatalf("change log (four creates, a refused dry run, a run and a delete; no reads): %s %v", log, err)
	}

	answered := make(chan error, 1)
	go func() {
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "run", Arguments: map[string]any{"routine": "wait"}})
		if err == nil && (!res.IsError || !strings.Contains(resultText(res), "daemon stopped")) {
			err = errors.New(resultText(res))
		}
		answered <- err
	}()
	deadline := time.Now().Add(20 * time.Second)
	for _, err := os.Stat(started); err != nil; _, err = os.Stat(started) {
		time.Sleep(50 * time.Millisecond)
		if time.Now().After(deadline) {
			t.Fatal("the run never started")
		}
	}
	stop()
	select {
	case err := <-answered:
		if err != nil {
			t.Errorf("a call in flight when the daemon stopped wasn't answered saying so: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("a call in flight was still unanswered after the daemon stopped")
	}
	if again, _, _ := servedEndpoint(t, s); again != e {
		t.Errorf("a restart moved the endpoint: %+v, then %+v", e, again)
	}
}

func TestAServerWhoseBinaryWasReplacedAsksToBeReconnected(t *testing.T) {
	s := testServer(t)
	link := filepath.Join(t.TempDir(), "cli")
	if err := os.Symlink(s.exe, link); err != nil {
		t.Fatal(err)
	}
	s.exe, s.binary = link, binaryOf(link)
	cs := mcpSession(t, s, false)
	call := func() *sdk.CallToolResult {
		t.Helper()
		return ok(cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "guide"}))(t)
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
		res, err := app.CallTool(ctx, &sdk.CallToolParams{Name: "runs", Arguments: map[string]any{"limit": 0, "json": true}})
		if err == nil {
			s.runs = pluginapi.ResultText(res)
		}
		return sdk.NewServer(&sdk.Implementation{Name: "probe"}, nil), nil
	}}}
	a := ok(loadTest(filepath.Join(t.TempDir(), "config.yaml"), []pluginapi.Plugin{probe}))(t)
	s := ok(a.Plugins.Connect(context.Background(), "probe"))(t)
	_ = s.Close()
	r := <-got
	if r.err != nil || !slices.Contains(r.tools, "runs_show") || slices.Contains(r.tools, "run") || !strings.Contains(r.runs, `"runs": []`) {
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
