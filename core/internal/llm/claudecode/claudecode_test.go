package claudecode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/internal/clitest"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

func TestClaudeModel(t *testing.T) {
	for in, want := range map[string]string{"": "", "anthropic/claude-haiku-5-5": "claude-haiku-5-5", "claude-opus-5-5": "claude-opus-5-5"} {
		if got, err := ClaudeModel(in); err != nil || got != want {
			t.Errorf("ClaudeModel(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ClaudeModel("googleai/gemini-flash"); err == nil {
		t.Error("non-Claude model should be rejected")
	}
}

func TestClaudeBuiltinsAndSessionIDs(t *testing.T) {
	if err := CheckClaudeBuiltins([]string{"shell"}); err == nil {
		t.Error("claude-code took a Codex name")
	}
	if llm.PicksSessionID(&llm.CLI{Tool: &ClaudeCode{}}) {
		t.Error("claude-code takes the caller's session IDs")
	}
}

func TestEnvDisablesMemoryAndAPIKey(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-x")
	t.Setenv("CLAUDE_CODE_DISABLE_AUTO_MEMORY", "0")
	env := strings.Join((&ClaudeCode{}).env(), "\n")
	for _, want := range []string{"CLAUDE_CODE_DISABLE_AUTO_MEMORY=1", "CLAUDE_CODE_DISABLE_ORG_MEMORY=1"} {
		if !strings.Contains(env, want) {
			t.Errorf("env lacks %s", want)
		}
	}
	if strings.Contains(env, "ANTHROPIC_API_KEY") || strings.Contains(env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=0") {
		t.Error("env leaks the API key or a memory override")
	}
}

func TestClaudeCodeEnvironment(t *testing.T) {
	folder := t.TempDir()
	_ = os.WriteFile(filepath.Join(folder, "CLAUDE.md"), []byte("Use the staging API.\n"), 0o600)
	cc := &ClaudeCode{Path: "claude"}
	base := llm.CLIRun{System: "sys", MCP: llm.MCPEndpoint{Name: "autono", URL: "http://x", Token: "t"}, MaxTurns: 3}

	r := base
	r.Folder, r.SaveSession, r.SessionID, r.BuiltinTools = folder, true, "6f1c2d6e-0000-4000-8000-000000000001", []string{"Read", "Bash"}
	cmd, err := cc.Command(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := clitest.ArgValue(cmd.Args, "--tools"); v != "Read,Bash" {
		t.Errorf("--tools %q", v)
	}
	if v, _ := clitest.ArgValue(cmd.Args, "--allowedTools"); v != "mcp__autono,Read,Bash" {
		t.Errorf("--allowedTools %q", v)
	}
	if v, _ := clitest.ArgValue(cmd.Args, "--session-id"); v != r.SessionID || slices.Contains(cmd.Args, "--no-session-persistence") {
		t.Errorf("saved session: %v", cmd.Args)
	}
	if sys, _ := clitest.ArgValue(cmd.Args, "--system-prompt"); !strings.Contains(sys, "Use the staging API.") || !strings.HasPrefix(sys, "sys") {
		t.Errorf("CLAUDE.md not added: %q", sys)
	}
	// One call to the app's tools may take as long as the routine allows,
	// not Claude Code's own minute.
	var mcpConfig struct {
		MCPServers map[string]struct {
			Timeout int64 `json:"timeout"`
		} `json:"mcpServers"`
	}
	if v, _ := clitest.ArgValue(cmd.Args, "--mcp-config"); json.Unmarshal([]byte(v), &mcpConfig) != nil ||
		mcpConfig.MCPServers["autono"].Timeout != time.Hour.Milliseconds() {
		t.Errorf("--mcp-config timeout: %q", v)
	}
	if v, _ := clitest.ArgValue(cmd.Args, "--setting-sources"); v != "" || !slices.Contains(cmd.Args, "--restricted") {
		t.Errorf("isolation flags: %v", cmd.Args)
	}

	// Dry run: only read-only built-ins; no session kept unless asked.
	r = base
	r.BuiltinTools, r.DryRun = []string{"Read", "Bash", "Edit", "Grep"}, true
	cmd, _ = cc.Command(context.Background(), r)
	if v, _ := clitest.ArgValue(cmd.Args, "--tools"); v != "Read,Grep" {
		t.Errorf("dry-run --tools %q", v)
	}
	if !slices.Contains(cmd.Args, "--no-session-persistence") || slices.Contains(cmd.Args, "--session-id") {
		t.Errorf("unsaved session: %v", cmd.Args)
	}
	if v, ok := clitest.ArgValue(cmd.Args, "--tools"); ok && v != "Read,Grep" {
		t.Errorf("tools %q", v)
	}

	r = base
	r.BuiltinTools = []string{"Bash(rm -rf *)"}
	if _, err := cc.Command(context.Background(), r); err == nil {
		t.Error("a tool pattern was accepted as a built-in name")
	}
}

func TestEffortReachesClaudeCode(t *testing.T) {
	args := func(effort string) string {
		cmd, err := (&ClaudeCode{Path: "/bin/claude"}).Command(context.Background(), llm.CLIRun{Effort: effort, MCP: llm.MCPEndpoint{Name: "autono"}})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(cmd.Args, " ")
	}
	if !strings.Contains(args("high"), "--effort high") || strings.Contains(args(""), "--effort") {
		t.Fatal("--effort only when the routine sets one")
	}
	if _, err := (&ClaudeCode{Path: "/bin/claude"}).Command(context.Background(), llm.CLIRun{Effort: "none", MCP: llm.MCPEndpoint{Name: "autono"}}); err == nil || !strings.Contains(err.Error(), "api backend") {
		t.Fatalf(`Claude Code must reject effort "none": %v`, err)
	}
}

func TestClaudeCodeStructuredOutput(t *testing.T) {
	cc := &ClaudeCode{Path: "claude"}
	cmd, err := cc.Command(context.Background(), llm.CLIRun{System: "s", MCP: llm.MCPEndpoint{Name: "autono", URL: "u", Token: "t"}, OutputSchema: clitest.FruitSchema})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := clitest.ArgValue(cmd.Args, "--json-schema"); !ok || !strings.Contains(v, `"letters"`) {
		t.Fatalf("--json-schema missing: %v", cmd.Args)
	}
	out, err := cc.Result(llm.CLIRun{}, []byte(`{"result":"{}","structured_output":{"fruit":"fig","letters":3},"usage":{}}`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := out.Structured.(map[string]any); m["fruit"] != "fig" {
		t.Fatalf("structured: %#v", out.Structured)
	}
}
