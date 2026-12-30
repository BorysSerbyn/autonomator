package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
)

func TestClaudeCodeMCPServer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	p, path := Protocols.Newest(), filepath.Join(dir, ".claude.json")
	want := llm.MCPRegistration{URL: "http://127.0.0.1:5555/mcp", Helper: "'/bin/app' mcp token"}
	problem := func() string {
		t.Helper()
		problem, err := mcpConfig("", p, "app").Problem(context.Background(), want)
		if err != nil {
			t.Fatal(err)
		}
		return problem
	}
	if problem() == "" {
		t.Error("no config file, no problem")
	}
	_ = os.WriteFile(path, []byte(`{"projects":{"/x":{"mcpServers":{"app":{"type":"http","url":"http://127.0.0.1:5555/mcp"}}}},`+
		`"mcpServers":{"app":{"type":"stdio","command":"/bin/app","args":["mcp","serve"],"env":{}}}}`), 0o600)
	if problem() == "" {
		t.Error("an earlier mcp serve over stdio, no problem")
	}
	_ = os.WriteFile(path, []byte(`{"mcpServers":{"app":{"type":"http","url":"http://127.0.0.1:5555/mcp","headersHelper":"'/bin/app' mcp token","timeout":3600000}}}`), 0o600)
	if got := problem(); got != "" {
		t.Errorf("registered, yet: %q", got)
	}
	want.Helper = "'/bin/other' mcp token"
	if problem() == "" {
		t.Error("another helper, no problem")
	}
	want.Helper = "'/bin/app' mcp token"
	_ = os.WriteFile(path, []byte(`{"mcpServers":{"app":{"type":"sse","url":"http://127.0.0.1:5555/mcp","headersHelper":"'/bin/app' mcp token"}}}`), 0o600)
	if problem() == "" {
		t.Error("the URL over SSE, no problem")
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
	sees, err := p.StatusLineUsage(in)
	session, weekly := sees.Session, sees.Weekly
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
