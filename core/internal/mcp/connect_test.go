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

func stuck() pluginapi.ServerSpec {
	if runtime.GOOS == "windows" {
		return pluginapi.ServerSpec{Command: "powershell.exe", Args: []string{"-NoProfile", "-Command", "Start-Sleep 60"}}
	}
	return pluginapi.ServerSpec{Command: "/bin/sh", Args: []string{"-c", "cat >/dev/null"}}
}

func TestConnectGivesUpOnAServerThatNeverAnswers(t *testing.T) {
	orig := ConnectTimeout
	ConnectTimeout = 300 * time.Millisecond
	t.Cleanup(func() { ConnectTimeout = orig })
	_, err := (&Client{}).Connect(context.Background(), "stuck", stuck())
	if err == nil || !strings.Contains(err.Error(), "connect stuck: no answer after 300ms") {
		t.Fatalf("err = %v", err)
	}
}

func TestACancelledConnectSaysSo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := (&Client{}).Connect(ctx, "stuck", stuck())
	if err == nil || strings.Contains(err.Error(), "no answer") {
		t.Fatalf("err = %v", err)
	}
}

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
