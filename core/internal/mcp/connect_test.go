package mcp

import (
	"context"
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
