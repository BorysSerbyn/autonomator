package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestEveryJSONCommandDeclaresItsOutput(t *testing.T) {
	root := NewRoot(nil)
	outputs := JSONOutputs(root)
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Hidden {
			return
		}
		if c.Runnable() && c.Flag("json") != nil {
			if path := strings.TrimPrefix(c.CommandPath(), "autono "); outputs[path] == nil {
				t.Errorf("%q has a --json flag that doesn't declare its output (use jsonFlag)", path)
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	if len(outputs) == 0 {
		t.Fatal("no command declares a JSON output")
	}
}

func TestJSONErrors(t *testing.T) {
	root := NewRoot(nil)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs([]string{"--config", filepath.Join(t.TempDir(), "config.yaml"), "settings", "list", "--scope", "bogus", "--json"})
	var e ErrorOutput
	if err := execute(root); err == nil || json.Unmarshal(out.Bytes(), &e) != nil || !strings.Contains(e.Error, "unknown --scope") {
		t.Errorf("--json failure printed %q (err %v)", out.String(), err)
	}
	root = NewRoot(nil)
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs([]string{"routines", "lsit"})
	if err := execute(root); err == nil || !strings.Contains(errOut.String(), "unknown command \"lsit\"") {
		t.Errorf("an unknown subcommand printed %q (err %v)", errOut.String(), err)
	}
}

func TestWatchStatus(t *testing.T) {
	swap(t, &watchPoll, 10*time.Millisecond)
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
		must(t, json.Unmarshal(lines.Bytes(), &s))
		return s
	}
	if s := next(); s.Health != runstatus.HealthNone {
		t.Fatalf("missing file: %+v", s)
	}
	must(t, runstatus.Heartbeat(path, time.Now(), time.Minute))
	if s := next(); s.ValidUntil == nil {
		t.Fatalf("after a heartbeat: %+v", s)
	}
	cancel()
	go func() { _, _ = io.Copy(io.Discard, r) }()
	must(t, <-done)
}
