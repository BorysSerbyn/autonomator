package mcp

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"
)

func stuck() ServerSpec {
	if runtime.GOOS == "windows" {
		return ServerSpec{Command: "powershell.exe", Args: []string{"-NoProfile", "-Command", "Start-Sleep 60"}}
	}
	return ServerSpec{Command: "/bin/sh", Args: []string{"-c", "cat >/dev/null"}}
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
