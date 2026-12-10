package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestClaudeCodeMCPServer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	p, path := Protocols.Newest(), filepath.Join(dir, ".claude.json")
	if _, ok, err := p.MCPServer("app"); ok || err != nil {
		t.Errorf("no config file: %v %v", ok, err)
	}
	if problem, _ := mcpConfig("", p, "app").Problem(context.Background()); problem == "" {
		t.Error("no server, no problem")
	}
	_ = os.WriteFile(path, []byte(`{"projects":{"/x":{"mcpServers":{"app":{"command":"/p"}}}},`+
		`"mcpServers":{"app":{"type":"stdio","command":"/bin/sh","args":["mcp","serve"],"env":{}}}}`), 0o600)
	s, ok, err := p.MCPServer("app")
	if err != nil || !ok || s.Command != "/bin/sh" || len(s.Args) != 2 {
		t.Errorf("registered: %+v %v %v", s, ok, err)
	}
	if problem, err := mcpConfig("", p, "app").Problem(context.Background()); problem != "" || err != nil {
		t.Errorf("registered, yet: %q %v", problem, err)
	}
	if _, ok, _ := p.MCPServer("other"); ok {
		t.Error("found a server that isn't there")
	}
	gone := filepath.ToSlash(filepath.Join(t.TempDir(), "gone", "app"))
	_ = os.WriteFile(path, []byte(`{"mcpServers":{"app":{"command":"`+gone+`"}}}`), 0o600)
	if problem, _ := mcpConfig("", p, "app").Problem(context.Background()); problem == "" {
		t.Error("a server whose command is gone, no problem")
	}
	_ = os.WriteFile(path, []byte(`{`), 0o600)
	if _, _, err := p.MCPServer("app"); err == nil {
		t.Error("a broken config file read as fine")
	}
}

func TestClaudeCodeStatusLine(t *testing.T) {
	in := []byte(`{"version":"` + Protocols.Newest().Since().String() + `","rate_limits":{"five_hour":{"used_percentage":42,"resets_at":1700000000},"seven_day":{"used_percentage":7}}}`)
	p, err := ForStatusLine(in)
	if err != nil || p != Protocols.Newest() {
		t.Fatalf("%v, %v", p, err)
	}
	session, weekly, err := p.StatusLineUsage(in)
	if err != nil || session == nil || session.UsedPercent != 42 || session.ResetsAt.Unix() != 1700000000 || weekly != nil {
		t.Fatalf("session %+v weekly %+v: %v", session, weekly, err)
	}
	if _, err := ForStatusLine([]byte(`{"version":"0.1.0"}`)); err == nil {
		t.Fatal("a Claude Code older than every implementation got one")
	}
	if p, _ := ForStatusLine([]byte(`{}`)); p != Protocols.Newest() {
		t.Fatal("no version: not the newest")
	}
	f, err := p.StatusLine()
	if err != nil || f.Key != "statusLine" || f.CommandField != "command" {
		t.Fatalf("format %+v %v", f, err)
	}
}
