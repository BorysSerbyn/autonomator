package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type serveClient struct {
	conn   *serve.Conn
	cmd    *exec.Cmd
	hello  *serve.Hello
	nextID int
}

func startServe(t *testing.T, cfg string, readOnly bool, prepare ...func(*exec.Cmd)) *serveClient {
	t.Helper()
	exe := ok(os.Executable())(t)
	args := []string{"--config", cfg, "serve"}
	if readOnly {
		args = append(args, "--read-only")
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), cliEnv+"=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	for _, p := range prepare {
		p(cmd)
	}
	stdin := ok(cmd.StdinPipe())(t)
	stdout := ok(cmd.StdoutPipe())(t)
	must(t, cmd.Start())
	c := &serveClient{conn: serve.NewConn(stdout, stdin, serve.MaxMessage), cmd: cmd}
	t.Cleanup(func() {
		_ = stdin.Close()
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			t.Errorf("serve didn't end with its session:\n%s", stderr.String())
		}
	})
	var m remote.Message
	if err := c.conn.Receive(&m); err != nil || m.Type != "hello" {
		t.Fatalf("%v %+v\n%s", err, m, stderr.String())
	}
	c.hello = m.Hello
	return c
}

func (c *serveClient) ask(t *testing.T, command string, args map[string]any) serve.Response {
	t.Helper()
	c.nextID++
	must(t, c.conn.Send(serve.Request{ID: c.nextID, Command: command, Args: args}))
	for {
		var m remote.Message
		must(t, c.conn.Receive(&m))
		if m.Type == "response" {
			if m.Response.ID != c.nextID {
				t.Fatalf("answered %d, asked %d", m.Response.ID, c.nextID)
			}
			return *m.Response
		}
	}
}

func (c *serveClient) publishes(t *testing.T) (rows map[string]json.RawMessage, status *runstatus.Status) {
	t.Helper()
	for rows == nil || status == nil {
		var m remote.Message
		must(t, c.conn.Receive(&m))
		switch m.Type {
		case "rows":
			rows = m.Rows
		case "status":
			status = m.Status
		}
	}
	return rows, status
}

func TestServeGoesOnSayingWhatEachNodeSaysOfItself(t *testing.T) {
	enginetest.UsePlanUsage(t)
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	enginetest.Daemon(t, a.Layout.Config())
	c := startServe(t, a.Layout.Config(), true)
	polledAgain := time.Now().Add(2500 * time.Millisecond)
	time.AfterFunc(time.Until(polledAgain), func() { _ = c.conn.Send(serve.Request{ID: 1, Command: "none"}) })
	statuses := 0
	for {
		var m remote.Message
		must(t, c.conn.Receive(&m))
		if m.Type == "response" {
			break
		}
		if m.Type != "status" {
			continue
		}
		statuses++
		i := slices.IndexFunc(m.Status.Nodes, func(n runstatus.Node) bool { return n.Key == "automation:standup" })
		if got := m.Status.Nodes[i].Summary; got != "Runs by hand" {
			t.Fatalf("status %d says %q", statuses, got)
		}
	}
	if statuses == 0 {
		t.Fatal("no status")
	}
}

func TestServe(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	enginetest.WritePrompt(t, a.Layout.Automations(), "fresh", "---\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n")
	enginetest.Daemon(t, cfg)
	c := startServe(t, cfg, false)
	if h := c.hello; h.App != product.Name || h.Protocol != serve.Protocol {
		t.Fatalf("%+v", h)
	}
	if rows, _ := c.publishes(t); !strings.Contains(string(rows["automations"]), `"standup"`) {
		t.Fatalf("%s", rows["automations"])
	}
	if res := c.ask(t, "automations list", nil); res.ExitCode == 0 {
		t.Fatalf("asked what it publishes: %+v", res)
	}
	if res := c.ask(t, "automations pause", map[string]any{"automation": "standup"}); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	for want, args := range map[string]map[string]any{
		"unknown argument":                   {"automation": "standup", "--config": "/elsewhere"},
		"--config=/elsewhere":                {"automation": "--config=/elsewhere"},
		"this core only":                     {"automation": "homelab:standup"},
		"can't be resumed from another core": {"automation": "fresh"},
	} {
		command := "automations show"
		if want == "can't be resumed from another core" {
			command = "automations resume"
		}
		if res := c.ask(t, command, args); res.ExitCode == 0 || !strings.Contains(res.Error+string(res.Output), want) {
			t.Errorf("%v: %+v", args, res)
		}
	}
	if res := c.ask(t, "automations logs", map[string]any{"automation": "standup", "out": "/tmp/x.zip"}); res.ExitCode == 0 {
		t.Errorf("logs took --out: %+v", res)
	}
	if res := c.ask(t, "runs", map[string]any{"routine": "../../elsewhere"}); res.ExitCode == 0 {
		t.Errorf("runs read outside the history: %+v", res)
	}
	if res := c.ask(t, "automations resume", map[string]any{"automation": "standup"}); res.ExitCode != 0 {
		t.Errorf("a trusted routine wasn't resumed: %+v", res)
	}
	ro := startServe(t, cfg, true)
	if res := ro.ask(t, "automations pause", map[string]any{"automation": "standup"}); res.ExitCode == 0 {
		t.Errorf("read-only paused: %+v", res)
	}
	if res := ro.ask(t, "notifications ack", map[string]any{"id": []string{"x"}}); res.ExitCode == 0 || !strings.Contains(res.Error, "doesn't run") {
		t.Errorf("read-only acknowledged: %+v", res)
	}
	var graph runstatus.Status
	if res := ro.ask(t, "status", map[string]any{"detail": "graph", "hide": []any{"automation"}}); res.ExitCode != 0 || json.Unmarshal(res.Output, &graph) != nil ||
		graph.Graph == nil || !slices.ContainsFunc(graph.Graph.Legend, func(k runstatus.LegendGroup) bool { return k.Word == "automation" && !k.Shown }) {
		t.Errorf("read-only drew no graph: %+v", res)
	}
	for _, more := range []map[string]any{{"watch": true}, {"check": true}, {"name": "standup"}} {
		if res := ro.ask(t, "status", more); res.ExitCode == 0 {
			t.Errorf("status %v over serve: %+v", more, res)
		}
	}
	if ro.hello.ReadOnlyKey {
		t.Errorf("a key that isn't forced is read-only: %+v", ro.hello)
	}
	asked := func(command string) func(*exec.Cmd) {
		return func(c *exec.Cmd) { c.Env = append(c.Env, "SSH_ORIGINAL_COMMAND="+command) }
	}
	following := startServe(t, cfg, false, asked("autono serve --read-only"))
	if h := following.hello; h.ReadOnlyKey {
		t.Errorf("following through a key that may act: %+v", h)
	}
	if res := following.ask(t, "automations pause", map[string]any{"automation": "standup"}); res.ExitCode == 0 {
		t.Errorf("a session asked read-only paused: %+v", res)
	}
	if h := startServe(t, cfg, true, asked("autono serve")).hello; !h.ReadOnlyKey {
		t.Errorf("a key forced read-only: %+v", h)
	}
}

func TestClientOverServe(t *testing.T) {
	a := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	exe := ok(os.Executable())(t)
	enginetest.Daemon(t, a.Layout.Config())
	serve := serve.Command{Path: exe, Args: []string{"--config", a.Layout.Config(), "serve"}, Env: []string{cliEnv + "=1"}}
	ctx := context.Background()
	if res, err := remote.Once(ctx, serve, false, "automations show", map[string]any{"automation": "standup"}); err != nil || res.ExitCode != 0 || !strings.Contains(string(res.Output), `"standup"`) {
		t.Fatalf("%v %+v", err, res)
	}
	c := ok(remote.Dial(ctx, serve, false))(t)
	if c.Hello.App != product.Name {
		t.Fatalf("%+v", c.Hello)
	}
	if res, err := c.Do(ctx, "automations pause", map[string]any{"automation": "standup"}); err != nil || res.ExitCode != 0 {
		t.Fatalf("%v %+v", err, res)
	}
	must(t, c.Close())
	<-c.Done()
}
