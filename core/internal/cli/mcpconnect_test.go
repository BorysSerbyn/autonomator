package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/claudecode"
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
	case len(args) >= 6 && args[0] == "add" && args[1] == "--scope" && args[2] == "user" && args[4] == "--":
		if _, ok := servers[args[3]]; ok {
			return errors.New("already exists")
		}
		servers[args[3]] = map[string]any{"type": "stdio", "command": args[5], "args": args[6:], "env": map[string]any{}}
	default:
		return errors.New("unexpected claude mcp call")
	}
	cfg["mcpServers"] = servers
	b, _ := json.Marshal(cfg)
	return os.WriteFile(path, b, 0o600)
}

func fakeCodex(_ context.Context, _ string, args ...string) ([]byte, error) {
	path := filepath.Join(os.Getenv("CODEX_HOME"), "servers.json")
	type server struct {
		Name      string `json:"name"`
		Transport struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"transport"`
	}
	var list []server
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	save := func() ([]byte, error) {
		b, _ := json.Marshal(list)
		return nil, os.WriteFile(path, b, 0o600)
	}
	switch {
	case slices.Equal(args, []string{"mcp", "list", "--json"}):
		if list == nil {
			return []byte("[]"), nil
		}
		return json.Marshal(list)
	case len(args) == 3 && args[0] == "mcp" && args[1] == "remove":
		list = slices.DeleteFunc(list, func(s server) bool { return s.Name == args[2] })
		return save()
	case len(args) >= 5 && args[0] == "mcp" && args[1] == "add" && args[3] == "--":
		var s server
		s.Name, s.Transport.Type, s.Transport.Command, s.Transport.Args = args[2], "stdio", args[4], args[5:]
		list = append(list, s)
		return save()
	}
	return nil, errors.New("unexpected codex call: " + strings.Join(args, " "))
}

func claudeConfig() string { return filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), ".claude.json") }

func connectClaude(t *testing.T) {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	must(t, fakeClaude(context.Background(), "claude", claudecode.Protocols.Newest().MCPAddArgs("autono", []string{os.Args[0], "mcp", "serve"})...))
}

func TestMCPConnect(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	t.Setenv("CODEX_HOME", t.TempDir())
	a := enginetest.Fixture(t, nil, nil)
	cfg := a.Layout.Config()
	step := func() views.SetupStep {
		t.Helper()
		st, _, err := a.MCPStep()
		if err != nil {
			t.Fatal(err)
		}
		return views.Step(st)
	}
	if s := step(); s.Done || !s.Auto || !slices.Contains(s.Commands, "autono mcp connect") {
		t.Fatalf("not connected: %+v", s)
	}
	_ = os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"mcpServers":{"other":{"command":"x"}},"theme":"dark"}`), 0o600)
	mustCLI(t, cfg, "mcp", "connect")
	if s := step(); !s.Done {
		t.Errorf("connected, yet: %+v", s)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".claude.json"))
	if !strings.Contains(string(b), `"theme":"dark"`) || !strings.Contains(string(b), `"other"`) || !strings.Contains(string(b), `"args":["mcp","serve"]`) {
		t.Errorf("Claude Code's config: %s", b)
	}
	gone := filepath.ToSlash(filepath.Join(t.TempDir(), "gone", "autono"))
	_ = os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"mcpServers":{"autono":{"command":"`+gone+`","args":["mcp","serve"]}}}`), 0o600)
	if s := step(); s.Done {
		t.Errorf("a server whose command is gone counts: %+v", s)
	}
	enginetest.Set(t, cfg, "llm.backend", "codex")
	a.Reread()
	if c := cliJSON[MCPConnectOutput](t, cfg, "mcp", "connect"); len(c.Clients) != 2 || c.Already {
		t.Fatalf("connect on codex: %+v", c)
	}
	if s := step(); !s.Done || s.Title != "Codex connection" {
		t.Fatalf("connected, yet: %+v", s)
	}
	enginetest.Set(t, cfg, "llm.backend", "api")
}
