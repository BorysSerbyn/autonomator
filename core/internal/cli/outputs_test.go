package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestEveryJSONCommandDeclaresItsOutput(t *testing.T) {
	root := NewRoot()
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
	root := NewRoot()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs([]string{"--config", filepath.Join(t.TempDir(), "config.yaml"), "settings", "list", "--scope", "bogus", "--json"})
	var e ErrorOutput
	if err := execute(root); err == nil || json.Unmarshal(out.Bytes(), &e) != nil || !strings.Contains(e.Error, "unknown --scope") {
		t.Errorf("--json failure printed %q (err %v)", out.String(), err)
	}
	root = NewRoot()
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs([]string{"routines", "lsit"})
	if err := execute(root); err == nil || !strings.Contains(errOut.String(), "unknown command \"lsit\"") {
		t.Errorf("an unknown subcommand printed %q (err %v)", errOut.String(), err)
	}
}

func TestWatchStatusFollowsTheDaemon(t *testing.T) {
	a := enginetest.Fixture(t, nil, nil)
	enginetest.StopDaemon(a.Layout.Config())
	r, w := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = watchStatus(ctx, a.Client, engine.StatusQuery{Detail: runstatus.DetailAll}, views.HowDrawn{}, w)
		_ = w.Close()
		close(done)
	}()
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
	if s := next(); s.Head().Status.Health != runstatus.HealthError || len(s.Reaching()) != 1 || !strings.HasPrefix(s.Reaching()[0].Text, "the daemon isn't running") {
		t.Fatalf("no daemon: %+v", s)
	}
	enginetest.Daemon(t, a.Layout.Config())
	if s := next(); s.ValidUntil == nil || slices.ContainsFunc(s.Reaching(), func(r runstatus.Reason) bool { return strings.HasPrefix(r.Text, "the daemon isn't running") }) {
		t.Fatalf("its daemon's: %+v", s)
	}
	cancel()
	go func() { _, _ = io.Copy(io.Discard, r) }()
	<-done
}

func TestAutomationsListWatchPrintsEachChange(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.StopDaemon(cfg)
	r, w := io.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	done := make(chan struct{})
	go func() {
		root := NewRoot()
		root.SetOut(w)
		root.SetErr(io.Discard)
		root.SetArgs([]string{"--config", cfg, "automations", "list", "--watch"})
		_ = root.ExecuteContext(ctx)
		_ = w.Close()
		close(done)
	}()
	lines := bufio.NewScanner(r)
	next := func() []views.HookView {
		t.Helper()
		if !lines.Scan() {
			t.Fatal("no line")
		}
		var rows []views.HookView
		must(t, json.Unmarshal(lines.Bytes(), &rows))
		return rows
	}
	if rows := next(); rows == nil || len(rows) != 0 {
		t.Fatalf("no daemon: %+v", rows)
	}
	enginetest.Daemon(t, cfg)
	if rows := next(); len(rows) != 1 || rows[0].Name != "standup" || !rows[0].Enabled || rows[0].Health == runstatus.HealthOK {
		t.Fatalf("first, before the plan's usage turned out to be unreadable or after: %+v", rows)
	}
	if out, err := cli(t, cfg, "automations", "pause", "standup"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for rows := next(); rows[0].Enabled; rows = next() {
		if rows[0].Health == runstatus.HealthOK {
			t.Fatalf("said to be fine before everything was heard: %+v", rows)
		}
	}
	mustCLI(t, cfg, "settings", "set", "automations.standup.llmProviders", "codex, claude-code model=opus")
	for rows := next(); !slices.Equal(rowsOf(rows[0].LLMProviders), []string{"codex (Not set up)", "claude-code model=opus (Runs on this)"}); rows = next() {
		if len(rows) != 1 {
			t.Fatalf("its providers: %+v", rows)
		}
	}
	was := []string{"standup"}
	becomes := func(want ...string) {
		t.Helper()
		for {
			got := names(next(), func(r views.HookView) string { return r.Name })
			slices.Sort(got)
			if slices.Equal(got, want) {
				was = want
				return
			}
			if !slices.Equal(got, was) {
				t.Fatalf("from %q to %q, it printed %q", was, want, got)
			}
		}
	}
	const prompt = "---\nautonomator.llmProviders: [claude-code]\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n"
	if out, err := cliIn(t, cfg, prompt, "automations", "create", "added", "--from", "-"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	becomes("added", "standup")
	enginetest.WritePrompt(t, a.Layout.Automations(), "dropped-in", prompt)
	becomes("added", "dropped-in", "standup")
	mustCLI(t, cfg, "automations", "delete", "standup")
	becomes("added", "dropped-in")
	enginetest.WritePrompt(t, a.Layout.Automations(), "added", "---\n")
	becomes("dropped-in")
	if out := mustCLI(t, cfg, "automations", "list"); !strings.Contains(out, "warning: skipping "+automations.PromptPath(a.Layout.Automations(), "added")+": doesn't load: ") {
		t.Fatalf("a file that can't be read isn't said: %s", out)
	}
	enginetest.StopDaemon(cfg)
	if rows := next(); rows == nil || len(rows) != 0 {
		t.Fatalf("the daemon stopped: %+v", rows)
	}
	cancel()
	go func() { _, _ = io.Copy(io.Discard, r) }()
	<-done
}

func rowsOf(l *views.LLMProvidersView) (rows []string) {
	for _, p := range l.List {
		row := p.Text
		if note := p.RunsOnText + p.Skipped; note != "" {
			row += " (" + note + ")"
		}
		rows = append(rows, row)
	}
	return rows
}

type settingOut struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}
