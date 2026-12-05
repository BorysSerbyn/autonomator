package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// status --watch prints the status at once, then a line each time the file
// changes (a missing file is an empty status), and stops with its context.
func TestWatchStatus(t *testing.T) {
	orig := watchPoll
	watchPoll = 10 * time.Millisecond
	t.Cleanup(func() { watchPoll = orig })
	path := filepath.Join(t.TempDir(), "run-status.json")
	r, w := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- watchStatus(ctx, path, w); _ = w.Close() }()
	lines := bufio.NewScanner(r)
	next := func() runstatus.Status {
		t.Helper()
		if !lines.Scan() {
			t.Fatal("no line")
		}
		var s runstatus.Status
		if err := json.Unmarshal(lines.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := next(); s.Health != runstatus.HealthNone {
		t.Fatalf("missing file: %+v", s)
	}
	if err := runstatus.Heartbeat(path, time.Now(), time.Minute); err != nil {
		t.Fatal(err)
	}
	if s := next(); s.ValidUntil == nil {
		t.Fatalf("after a heartbeat: %+v", s)
	}
	cancel()
	go func() { _, _ = io.Copy(io.Discard, r) }()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// The MCP server never offers a tool that doesn't end.
func TestStatusWatchNotOverMCP(t *testing.T) {
	tools := toolMap(testServer(t, false))
	props := tools["status"].tool.InputSchema.(map[string]any)["properties"].(map[string]any)
	if _, ok := props["watch"]; ok {
		t.Fatal("status --watch is an MCP argument")
	}
}

// status in words: health, its summary when it has one, then the reasons;
// attention says what needs acknowledging, and with error it's among them.
func TestPrintStatus(t *testing.T) {
	until := time.Now().Add(time.Minute)
	acks := runstatus.Reason{Acknowledge: true, Text: "Needs acknowledgement"}
	for name, tc := range map[string]struct {
		s    runstatus.Status
		want string
	}{
		"ok":        {runstatus.Status{Health: runstatus.HealthOK, Summary: "All good"}, "ok: All good\n"},
		"none":      {runstatus.Status{Health: runstatus.HealthNone, Summary: "No routines enabled"}, "none: No routines enabled\n"},
		"attention": {runstatus.Status{Health: runstatus.HealthAttention, Reasons: []runstatus.Reason{acks}}, "attention\n- Needs acknowledgement\n"},
		"error": {runstatus.Status{Health: runstatus.HealthError, Reasons: []runstatus.Reason{{Text: "standup failed", Failed: true}, acks}},
			"error\n- standup failed\n- Needs acknowledgement\n"},
		"remote": {runstatus.Status{Health: runstatus.HealthError, Reasons: []runstatus.Reason{
			{Remote: "homelab", Routine: "homelab:failing", Text: "failing failed", Failed: true},
			{Remote: "homelab", Text: "Needs acknowledgement", Acknowledge: true},
			{Remote: "nas", Text: "nas can't be reached (since 10:00)"},
			{Remote: "pi", Text: "pi's scheduler isn't running"},
		}}, "error\n- homelab: failing failed\n- homelab: Needs acknowledgement\n- nas can't be reached (since 10:00)\n- pi's scheduler isn't running\n"},
	} {
		tc.s.ValidUntil = &until
		var b strings.Builder
		printStatus(&b, &tc.s)
		if b.String() != tc.want {
			t.Errorf("%s: %q, want %q", name, b.String(), tc.want)
		}
	}
}
