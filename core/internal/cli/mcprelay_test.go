package cli

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func relayed(t *testing.T, cfg, protocol string, listChanged chan<- struct{}) *sdk.ClientSession {
	t.Helper()
	cmd := exec.Command(ok(os.Executable())(t), "--config", cfg, "mcp", "serve")
	cmd.Env = append(os.Environ(), cliEnv+"=1")
	c := sdk.NewClient(&sdk.Implementation{Name: "test"}, &sdk.ClientOptions{ToolListChangedHandler: func(context.Context, *sdk.ToolListChangedRequest) {
		if listChanged != nil {
			listChanged <- struct{}{}
		}
	}})
	cs := ok(c.Connect(context.Background(), &sdk.CommandTransport{Command: cmd}, &sdk.ClientSessionOptions{ProtocolVersion: protocol}))(t)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestRelayFollowsTheDaemon(t *testing.T) {
	s := testServer(t)
	ctx := context.Background()
	listChanged := make(chan struct{}, 10)
	cs := relayed(t, s.configPath, "2025-11-25", listChanged)
	call := func() *sdk.CallToolResult {
		t.Helper()
		return ok(cs.CallTool(ctx, &sdk.CallToolParams{Name: "guide"}))(t)
	}
	down := func(when string) {
		t.Helper()
		if text := cs.InitializeResult().Instructions; when == "at the start" && (!strings.Contains(text, "isn't running") || !strings.Contains(text, mcpInstructions)) {
			t.Errorf("the instructions a client started before the daemon keeps, which should say it isn't running, then the server's own: %s", text)
		}
		if tools := listTools(t, cs); len(tools) != 0 {
			t.Errorf("tools %s, with the daemon down: %v", when, tools)
		}
		if res := call(); !res.IsError || !strings.Contains(resultText(res), "isn't running") {
			t.Errorf("a call %s, with the daemon down: %s", when, resultText(res))
		}
	}
	announced := func(when string) {
		t.Helper()
		select {
		case <-listChanged:
		case <-time.After(15 * time.Second):
			t.Fatalf("the client wasn't told the tools changed %s", when)
		}
	}
	up := func(when string) {
		t.Helper()
		if tools := listTools(t, cs); len(tools) != 14 {
			t.Errorf("tools %s: %d", when, len(tools))
		}
		if res := call(); res.IsError {
			t.Errorf("a call %s: %s", when, resultText(res))
		}
	}

	down("at the start")
	_, _, stop := servedEndpoint(t, s)
	announced("once the daemon started")
	up("once the daemon started")
	if tools := listTools(t, relayed(t, s.configPath, "", nil)); len(tools) != 14 {
		t.Errorf("tools on the newest protocol: %d", len(tools))
	}

	stop()
	_, _, stop = servedEndpoint(t, s)
	up("after a restart")
	announced("after a restart")

	stop()
	down("once the daemon stopped")
}
