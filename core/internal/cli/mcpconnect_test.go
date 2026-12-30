package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
)

func fakeClaude(_ context.Context, _ string, args ...string) error {
	if len(args) == 0 || args[0] != "mcp" {
		return errors.New("not a claude mcp call")
	}
	args = args[1:]
	path := claudeConfig()
	cfg := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return err
		}
	}
	servers, _ := cfg["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	switch {
	case len(args) >= 4 && args[0] == "remove" && args[1] == "--scope" && args[2] == "user":
		delete(servers, args[3])
	case len(args) == 5 && args[0] == "add-json" && args[1] == "--scope" && args[2] == "user":
		if _, ok := servers[args[3]]; ok {
			return errors.New("already exists")
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(args[4]), &entry); err != nil {
			return err
		}
		servers[args[3]] = entry
	default:
		return errors.New("unexpected claude mcp call")
	}
	cfg["mcpServers"] = servers
	b, _ := json.Marshal(cfg)
	return os.WriteFile(path, b, 0o600)
}

func fakeCodex(_ context.Context, _ string, args ...string) ([]byte, error) {
	path := filepath.Join(os.Getenv("CODEX_HOME"), "config.toml")
	if len(args) != 3 || args[0] != "mcp" || args[1] != "remove" {
		return nil, errors.New("unexpected codex call: " + strings.Join(args, " "))
	}
	b, _ := os.ReadFile(path)
	lines := strings.Split(string(b), "\n")
	section := func(i int) string {
		name, _ := strings.CutPrefix(strings.TrimSpace(lines[i]), "[mcp_servers.")
		return strings.Trim(name, `]"`)
	}
	var kept []string
	for i := 0; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "[mcp_servers.") && section(i) == args[2] {
			for i+1 < len(lines) && !strings.HasPrefix(lines[i+1], "[") {
				i++
			}
			continue
		}
		kept = append(kept, lines[i])
	}
	return nil, os.WriteFile(path, []byte(strings.Join(kept, "\n")), 0o600)
}

func claudeConfig() string { return filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), ".claude.json") }

func connectClaude(t *testing.T, cfg string) {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	e := mcp.Endpoint{URL: "http://127.0.0.1:1/mcp", Token: "token"}
	must(t, e.Save(engine.LayoutOf(cfg).MCPEndpoint()))
	want := ok(llm.AppMCPServer(e.URL, cfg))(t)
	must(t, fakeClaude(context.Background(), "claude", claudecode.Protocols.Newest().MCPAddArgs("autono", want)...))
}

func defaultConfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	return ok(config.DefaultPath())(t)
}

func TestTheDaemonConnectsClaudeCode(t *testing.T) {
	a := enginetest.FixtureAt(t, defaultConfig(t), nil, nil)
	cfg := a.Layout.Config()
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	read := func() string {
		b, _ := os.ReadFile(filepath.Join(dir, ".claude.json"))
		return string(b)
	}
	config := func(done func(string) bool) string {
		deadline := time.Now().Add(10 * time.Second)
		for !done(read()) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		return read()
	}
	_ = os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"mcpServers":{"other":{"command":"x"}},"theme":"dark"}`), 0o600)
	enginetest.Set(t, cfg, "mcp.connect", "false")
	s := testServer(t)
	s.configPath = cfg
	e, _, _ := servedEndpoint(t, s)
	_, _ = cli(t, cfg, "doctor")
	if strings.Contains(read(), "autono") {
		t.Fatalf("connected with mcp.connect off: %s", read())
	}
	enginetest.Set(t, cfg, "mcp.connect", "true")
	_, _ = cli(t, cfg, "doctor")
	codex := func() string {
		b, _ := os.ReadFile(filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"))
		return string(b)
	}
	if strings.Contains(codex(), "autono") {
		t.Fatalf("connected Codex, which isn't set up: %s", codex())
	}
	mustCLI(t, cfg, "providers", "add", "codex")
	_, _ = cli(t, cfg, "doctor")
	if !strings.Contains(codex(), e.URL) {
		t.Fatalf("Codex is set up, and isn't connected: %s", codex())
	}
	byURL := func(b string) bool { return strings.Contains(b, `"url":"`+e.URL+`"`) }
	helper := ok(json.Marshal(ok(llm.AppMCPServer(e.URL, cfg))(t).Helper))(t)
	if b := config(byURL); !byURL(b) || !strings.Contains(b, `"headersHelper":`+string(helper)) ||
		!strings.Contains(b, `"theme":"dark"`) || !strings.Contains(b, `"other"`) {
		t.Fatalf("Claude Code's config: %s", b)
	}
	_ = os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"mcpServers":{"autono":{"command":"/x/autono","args":["mcp","serve"]}}}`), 0o600)
	_, _ = cli(t, cfg, "doctor")
	if b := config(byURL); !byURL(b) {
		t.Errorf("an earlier mcp serve over stdio was kept: %s", b)
	}
	codexConfig := filepath.Join(os.Getenv("CODEX_HOME"), "config.toml")
	_ = os.WriteFile(codexConfig, []byte("model = \"o4\"\n\n[mcp_servers.autono]\ncommand = \"/x/autono\"\nargs = [\"mcp\", \"serve\"]\n"), 0o600)
	enginetest.AddProvider(t, cfg, "codex", nil)
	if c := cliJSON[MCPConnectOutput](t, cfg, "mcp", "connect"); len(c.Clients) != 2 || c.URL != e.URL {
		t.Fatalf("connect on codex: %+v", c)
	}
	want := ok(llm.AppMCPServer(e.URL, cfg))(t)
	b, _ := os.ReadFile(codexConfig)
	if strings.Contains(string(b), "/x/autono") || !strings.Contains(string(b), `url = "`+e.URL+`"`) || !strings.Contains(string(b), string(ok(json.Marshal(want.Helper))(t))) ||
		!strings.Contains(string(b), "tool_timeout_sec = 3600") || !strings.Contains(string(b), `model = "o4"`) {
		t.Errorf("Codex's config: %s", b)
	}
	must(t, os.WriteFile(codexConfig, []byte("[mcp_servers.\"autono\"]\nurl = '"+e.URL+"'\nhttp_headers_helper = 'stale'\n"), 0o600))
	cliJSON[MCPConnectOutput](t, cfg, "mcp", "connect")
	if b, _ := os.ReadFile(codexConfig); strings.Contains(string(b), "stale") || !strings.Contains(string(b), string(ok(json.Marshal(want.Helper))(t))) {
		t.Errorf("a stale helper in Codex's config was kept: %s", b)
	}
}

func TestOnlyTheDefaultConfigsDaemonConnects(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	s := testServer(t)
	enginetest.AddProvider(t, s.configPath, "claude-code", nil)
	servedEndpoint(t, s)
	_, _ = cli(t, s.configPath, "doctor")
	time.Sleep(time.Second)
	if b, _ := os.ReadFile(claudeConfig()); strings.Contains(string(b), "autono") {
		t.Fatalf("a daemon of another config registered: %s", b)
	}
	if c := cliJSON[MCPConnectOutput](t, s.configPath, "mcp", "connect"); len(c.Clients) == 0 {
		t.Fatalf("asked, it registers any config: %+v", c)
	}
}

func TestADaemonServingNoMCPLeavesTheClientsAlone(t *testing.T) {
	a := enginetest.FixtureAt(t, defaultConfig(t), nil, nil)
	cfg := a.Layout.Config()
	enginetest.Daemon(t, cfg)
	if out, _ := cli(t, cfg, "doctor"); strings.Contains(out, "never served MCP") {
		t.Fatalf("doctor: %s", out)
	}
	cliFails(t, cfg, "never served MCP", "mcp", "connect")
}
