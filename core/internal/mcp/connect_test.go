package mcp

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// stuck is a server that starts and never answers.
func stuck() pluginapi.ServerSpec {
	if runtime.GOOS == "windows" {
		return pluginapi.ServerSpec{Command: "powershell.exe", Args: []string{"-NoProfile", "-Command", "Start-Sleep 60"}}
	}
	return pluginapi.ServerSpec{Command: "sleep", Args: []string{"60"}}
}

// A server that never answers fails the connect, saying so, instead of
// hanging whatever needed it.
func TestConnectGivesUpOnAServerThatNeverAnswers(t *testing.T) {
	orig := ConnectTimeout
	ConnectTimeout = 300 * time.Millisecond
	t.Cleanup(func() { ConnectTimeout = orig })
	_, err := (&Client{}).Connect(context.Background(), "stuck", stuck())
	if err == nil || !strings.Contains(err.Error(), "connect stuck: no answer after 300ms") {
		t.Fatalf("err = %v", err)
	}
}

// Ended by its caller, a connect says so rather than that it got no answer.
func TestACancelledConnectSaysSo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := (&Client{}).Connect(ctx, "stuck", stuck())
	if err == nil || strings.Contains(err.Error(), "no answer") {
		t.Fatalf("err = %v", err)
	}
}

// A local server's command gets its spec's environment on top of ours.
func TestCommandEnv(t *testing.T) {
	cmd := command(pluginapi.ServerSpec{Command: "srv", Env: map[string]string{"TOKEN": "s3cret", "MODE": "fast"}})
	env := map[string]bool{}
	for _, kv := range cmd.Env {
		env[kv] = true
	}
	if !env["TOKEN=s3cret"] || !env["MODE=fast"] || len(cmd.Env) != len(os.Environ())+2 {
		t.Fatalf("env = %v", cmd.Env)
	}
}
