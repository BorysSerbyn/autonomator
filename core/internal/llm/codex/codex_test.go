package codex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/internal/clitest"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

func codexConfig(args []string) map[string]string {
	out := map[string]string{}
	for i, a := range args {
		if a == "--config" && i+1 < len(args) {
			k, v, _ := strings.Cut(args[i+1], "=")
			out[k] = v
		}
	}
	return out
}

var codexBase = llm.CLIRun{System: "sys", MCP: llm.MCPEndpoint{Name: "autono", URL: "http://127.0.0.1:5555/mcp", Token: "secret-token"}, MaxTurns: 30}

func TestCodexCommandLine(t *testing.T) {
	t.Setenv("CODEX_API_KEY", "sk-x")
	t.Setenv("OPENAI_API_KEY", "sk-y")
	r := codexBase
	r.Model, r.Effort = "openai/gpt-5.5", "high"
	cmd, err := (&Codex{Path: "/bin/codex"}).Command(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	cfg := codexConfig(cmd.Args)
	if v, _ := clitest.ArgValue(cmd.Args, "--sandbox"); v != "read-only" || !slices.Contains(cmd.Args, "--ephemeral") ||
		!slices.Contains(cmd.Args, "--ignore-user-config") || cmd.Args[len(cmd.Args)-1] != "-" {
		t.Errorf("command line %q", cmd.Args)
	}
	if v, _ := clitest.ArgValue(cmd.Args, "--model"); v != "gpt-5.5" || cfg["approval_policy"] != `"never"` || cfg["model_reasoning_effort"] != `"high"` ||
		cfg["features.shell_tool"] != "false" || cfg["web_search"] != `"disabled"` || cfg["mcp_servers.autono.url"] != `"http://127.0.0.1:5555/mcp"` {
		t.Errorf("config %v", cfg)
	}
	env := strings.Join(cmd.Env, "\n")
	if !strings.Contains(env, "AUTONOMATOR_MCP_TOKEN=secret-token") || strings.Contains(env, "CODEX_API_KEY") || strings.Contains(env, "OPENAI_API_KEY") {
		t.Errorf("env: token missing, or an API key leaked")
	}
	if strings.Contains(strings.Join(cmd.Args, " "), "secret-token") {
		t.Error("the token is on the command line")
	}
}

func TestCodexEnvironment(t *testing.T) {
	c := &Codex{Path: "codex"}
	all := []string{"shell", "write", "network", "web_search", "view_image"}

	r := codexBase
	r.BuiltinTools = all
	cmd, err := c.Command(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	cfg := codexConfig(cmd.Args)
	if v, _ := clitest.ArgValue(cmd.Args, "--sandbox"); v != "workspace-write" || cfg["sandbox_workspace_write.network_access"] != "true" ||
		cfg["features.shell_tool"] != "true" || cfg["features.view_image"] != "true" || cfg["web_search"] != `"live"` {
		t.Errorf("every built-in allowed: %q", cmd.Args)
	}

	r.DryRun = true
	cmd, _ = c.Command(context.Background(), r)
	cfg = codexConfig(cmd.Args)
	if v, _ := clitest.ArgValue(cmd.Args, "--sandbox"); v != "read-only" {
		t.Errorf("dry run sandbox %q", v)
	}
	if _, ok := cfg["sandbox_workspace_write.network_access"]; ok {
		t.Error("a dry run got network access")
	}
	if cfg["features.shell_tool"] != "true" || cfg["web_search"] != `"live"` {
		t.Errorf("a dry run keeps the read-only built-ins: %v", cfg)
	}

	folder := t.TempDir()
	_ = os.WriteFile(filepath.Join(folder, "AGENTS.md"), []byte("Use the staging API.\n"), 0o600)
	r = codexBase
	r.Folder, r.SaveSession = folder, true
	cmd, _ = c.Command(context.Background(), r)
	if slices.Contains(cmd.Args, "--ephemeral") {
		t.Error("a saved session is ephemeral")
	}
	var instructions string
	if err := json.Unmarshal([]byte(codexConfig(cmd.Args)["developer_instructions"]), &instructions); err != nil ||
		!strings.HasPrefix(instructions, "sys") || !strings.Contains(instructions, "Use the staging API.") {
		t.Errorf("AGENTS.md not added: %q %v", instructions, err)
	}
}

func TestCodexOutputSchema(t *testing.T) {
	r := codexBase
	r.TempDir, r.OutputSchema = t.TempDir(), clitest.FruitSchema
	cmd, err := (&Codex{Path: "codex"}).Command(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	path, ok := clitest.ArgValue(cmd.Args, "--output-schema")
	if !ok || filepath.Dir(path) != r.TempDir {
		t.Fatalf("--output-schema %q, want a file in the run's temp folder", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	_ = json.Unmarshal(b, &s)
	if s["additionalProperties"] != false || len(stringList(s["required"])) != len(s["properties"].(map[string]any)) {
		t.Fatalf("not strict: %s", b)
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "codex", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCodexResult(t *testing.T) {
	c := &Codex{}
	saved := llm.CLIRun{SaveSession: true}

	out, err := c.Result(saved, readFixture(t, "success.jsonl"), nil, nil)
	if err != nil || out.Text != "pineapple" || out.SessionID != "019a7c3e-5d1b-7f20-9c11-3a5e2b8d4f60" {
		t.Fatalf("success: %+v %v", out, err)
	}
	if out.InputTokens != 12034 || out.CachedTokens != 9984 || out.OutputTokens != 187 {
		t.Errorf("usage: %+v", out)
	}
	if out, _ := c.Result(llm.CLIRun{}, readFixture(t, "success.jsonl"), nil, nil); out.SessionID != "" {
		t.Error("a session that wasn't saved is reported")
	}

	r := llm.CLIRun{OutputSchema: map[string]any{"type": "object", "required": []any{"fruit", "letters"}, "properties": map[string]any{
		"fruit": map[string]any{"type": "string"}, "letters": map[string]any{"type": "integer"}, "note": map[string]any{"type": "string"},
	}}}
	out, err = c.Result(r, readFixture(t, "structured.jsonl"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := out.Structured.(map[string]any); m["fruit"] != "fig" || len(m) != 2 {
		t.Errorf("structured: %#v", out.Structured)
	}
	if _, err := c.Result(r, readFixture(t, "success.jsonl"), nil, nil); err == nil || !strings.Contains(err.Error(), "isn't the JSON") {
		t.Errorf("non-JSON result with a schema: %v", err)
	}

	if out, err := c.Result(llm.CLIRun{}, readFixture(t, "retried.jsonl"), nil, nil); err != nil || out.Text != "Done: nothing new today." {
		t.Errorf("retried: %+v %v", out, err)
	}

	exit := exec.Command("false").Run()
	out, err = c.Result(saved, readFixture(t, "turn-failed.jsonl"), nil, exit)
	if err == nil || !strings.Contains(err.Error(), "usage limit is reached") || !strings.Contains(err.Error(), "3:05 PM") {
		t.Errorf("usage limit: %v", err)
	}
	if out == nil || out.SessionID == "" {
		t.Error("a failed run's saved session isn't reported")
	}

	if _, err := c.Result(llm.CLIRun{}, readFixture(t, "no-final.jsonl"), nil, nil); err == nil || !strings.Contains(err.Error(), "without a final message") {
		t.Errorf("no final message: %v", err)
	}

	stderr := readFixture(t, "mcp-unauthorized.stderr")
	err = func() error { _, err := c.Result(llm.CLIRun{}, nil, stderr, exit); return err }()
	if err == nil || !strings.HasPrefix(err.Error(), "codex: the routine's tools couldn't be reached: thread/start: thread/start failed") ||
		strings.Contains(err.Error(), "codex login") || len(err.Error()) > 700 {
		t.Errorf("MCP server refused: %v", err)
	}
	if _, err := c.Result(llm.CLIRun{}, nil, []byte("Reading prompt from stdin...\nsomething broke\n"), exit); err == nil || !strings.Contains(err.Error(), "something broke") {
		t.Errorf("non-zero exit, plain stderr: %v", err)
	}
	if _, err := c.Result(llm.CLIRun{}, readFixture(t, "success.jsonl"), nil, exit); err == nil {
		t.Error("a non-zero exit passed")
	}
	if _, err := c.Result(llm.CLIRun{}, []byte(`{"type":"thread.started","thread_id":"x"}`+"\n"), nil, nil); err == nil ||
		!strings.Contains(err.Error(), "before its turn completed") {
		t.Errorf("cut off: %v", err)
	}
	if err := codexError("unexpected status 401 Unauthorized"); !strings.Contains(err.Error(), "codex login") {
		t.Errorf("sign-in: %v", err)
	}
}

func TestCodexModelAndEffort(t *testing.T) {
	for in, want := range map[string]string{"": "", "openai/gpt-5.5": "gpt-5.5", "gpt-5.5-codex": "gpt-5.5-codex"} {
		if got, err := Model(in); err != nil || got != want {
			t.Errorf("Model(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := Model("anthropic/claude-haiku-5-5"); err == nil || !strings.Contains(err.Error(), "only OpenAI models") {
		t.Errorf("a Claude model: %v", err)
	}
	for _, e := range []string{"", "max"} {
		if got, err := codexEffort(Protocols.Newest(), e); err != nil || got != e {
			t.Errorf("effort %q: %q %v", e, got, err)
		}
	}
	if _, err := codexEffort(Protocols.Newest(), "turbo"); err == nil {
		t.Error("an unknown effort was accepted")
	}
	r := codexBase
	cmd, _ := (&Codex{Path: "codex"}).Command(context.Background(), r)
	if slices.Contains(cmd.Args, "--model") {
		t.Error("no model should leave it to Codex")
	}
	if _, ok := codexConfig(cmd.Args)["model_reasoning_effort"]; ok {
		t.Error("no effort should leave it to the model")
	}
	r.Model = "anthropic/claude-haiku-5-5"
	if _, err := (&Codex{Path: "codex"}).Command(context.Background(), r); err == nil {
		t.Error("a Claude model ran on codex")
	}
}

func TestCodexBuiltins(t *testing.T) {
	if err := CheckCodexBuiltins([]string{"shell", "web_search"}); err != nil {
		t.Error(err)
	}
	for _, bad := range [][]string{{"Bash"}, {"network"}} {
		if err := CheckCodexBuiltins(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	got, _ := Protocols.Newest().AllowBuiltins([]string{"shell", "write", "network", "view_image"}, true)
	if len(got) != 2 || !got["shell"] || !got["view_image"] {
		t.Errorf("dry run: %v", got)
	}
}

func TestCodexThroughCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as codex")
	}
	script := filepath.Join(t.TempDir(), "codex")
	body := "#!/bin/sh\n" +
		`[ -n "$AUTONOMATOR_MCP_TOKEN" ] || { echo "no token" >&2; exit 1; }` + "\n" +
		`prompt=$(cat)` + "\n" +
		`echo '{"type":"thread.started","thread_id":"t-123"}'` + "\n" +
		`printf '{"type":"item.completed","item":{"id":"i","type":"agent_message","text":"%s"}}\n' "$prompt"` + "\n" +
		`echo '{"type":"turn.completed","usage":{"input_tokens":1,"cached_input_tokens":0,"output_tokens":1}}'` + "\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	b := &llm.CLI{Tool: &Codex{Path: script}}
	if !llm.PicksSessionID(b) {
		t.Fatal("codex picks its session IDs")
	}
	src := "---\nmodel: openai/gpt-5.5\n---\nSay hi."
	out, err := b.Run(context.Background(), llm.Job{Name: "t", Source: src, SaveSession: true})
	if err != nil || out.Text != "Say hi." || out.SessionID != "t-123" {
		t.Fatalf("saved: %+v %v", out, err)
	}
	if out, err := b.Run(context.Background(), llm.Job{Name: "t", Source: src}); err != nil || out.SessionID != "" {
		t.Fatalf("not saved: %+v %v", out, err)
	}
	var exit *exec.ExitError
	if _, err := b.Run(context.Background(), llm.Job{Name: "t", Source: "---\nmodel: googleai/gemini\n---\nx"}); err == nil || errors.As(err, &exit) {
		t.Fatalf("a non-OpenAI model: %v", err)
	}
}

func TestCodexResultRecorded(t *testing.T) {
	out, err := (&Codex{}).Result(llm.CLIRun{SaveSession: true}, readFixture(t, "recorded-0.171.0.jsonl"), nil, nil)
	if err != nil || out.Text != "pineapple" || out.SessionID != "01a1ff87-7bc8-7563-ac62-d49ae02c5096" ||
		out.InputTokens != 3003 || out.CachedTokens != 1800 || out.OutputTokens != 153 {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestTOMLString(t *testing.T) {
	if got := tomlString("a \"q\" <b>\ndel\x7f"); got != `"a \"q\" <b>\ndel\u007f"` {
		t.Errorf("tomlString = %s", got)
	}
}
