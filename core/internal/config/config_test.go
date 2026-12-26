package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
)

func TestLoadServers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	err := os.WriteFile(path, []byte(`
mcpServers:
  remote:
    url: https://dev.example.com/mcp
  extra:
    command: /usr/local/bin/extra-mcp
`), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, os.ReadFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCPServers["remote"].URL != "https://dev.example.com/mcp" || cfg.MCPServers["extra"].Command == "" {
		t.Fatalf("servers: %+v", cfg.MCPServers)
	}
}

func TestLoadRejectsUnknownServerFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := "mcpServers:\n  local:\n    command: /x\n    envSecrets: {A: b}\nsettings:\n  llm.backend: claude-code\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, os.ReadFile); err == nil || !strings.Contains(err.Error(), "envSecrets") {
		t.Fatalf("want an error naming envSecrets, got %v", err)
	}
	if err := os.WriteFile(path, []byte("settings:\n  llm.backend: claude-code\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, os.ReadFile); err != nil {
		t.Fatalf("settings-only config rejected: %v", err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, os.ReadFile); err != nil {
		t.Fatalf("empty config rejected: %v", err)
	}
}

func TestServerPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := "mcpServers:\n  keys:\n    command: /x\n    permissions: [input-monitoring, accessibility]\n  plain:\n    command: /y\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path, os.ReadFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.MCPServers["keys"]; strings.Join(got.Permissions, ",") != "accessibility,input-monitoring" || got.Command != "/x" {
		t.Fatalf("%+v", got)
	}
	if got := cfg.MCPServers["plain"].Permissions; len(got) != 0 {
		t.Fatalf("a server that declares none: %v", got)
	}
	if err := os.WriteFile(path, []byte("mcpServers:\n  keys:\n    command: /x\n    permissions: [keyboard]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, os.ReadFile); err == nil || !strings.Contains(err.Error(), `unknown permission "keyboard"`) {
		t.Fatalf("an unknown permission: %v", err)
	}
	if err := SetServer(path, "keys", Server{ServerSpec: mcp.ServerSpec{Command: "/z"}, Permissions: []string{"camera"}}); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(path, os.ReadFile); err != nil || strings.Join(cfg.MCPServers["keys"].Permissions, ",") != "camera" {
		t.Fatalf("written: %+v %v", cfg.MCPServers, err)
	}
	if err := SetServer(path, "keys", Server{ServerSpec: mcp.ServerSpec{Command: "/z"}, Permissions: []string{"keyboard"}}); err == nil {
		t.Fatal("wrote an unknown permission")
	}
}
