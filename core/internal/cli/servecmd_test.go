package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type serveClient struct {
	conn   *remote.Conn
	cmd    *exec.Cmd
	hello  *remote.Hello
	nextID int
}

func startServe(t *testing.T, cfg string, readOnly bool, prepare ...func(*exec.Cmd)) *serveClient {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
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
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &serveClient{conn: remote.NewConn(stdout, stdin), cmd: cmd}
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

func (c *serveClient) ask(t *testing.T, command string, args map[string]any) remote.Response {
	t.Helper()
	c.nextID++
	if err := c.conn.Send(remote.Request{ID: c.nextID, Command: command, Args: args}); err != nil {
		t.Fatal(err)
	}
	for {
		var m remote.Message
		if err := c.conn.Receive(&m); err != nil {
			t.Fatal(err)
		}
		if m.Type == "response" {
			if m.Response.ID != c.nextID {
				t.Fatalf("answered %d, asked %d", m.Response.ID, c.nextID)
			}
			return *m.Response
		}
	}
}

func TestServe(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	c := startServe(t, cfg, false)
	if h := c.hello; h.App != product.Name || h.BundleID != product.BundleID() || h.Protocol != remote.Protocol || h.ReadOnly {
		t.Fatalf("%+v", h)
	}
	if res := c.ask(t, "routines list", nil); res.ExitCode != 0 || !strings.Contains(string(res.Output), `"standup"`) {
		t.Fatalf("%+v", res)
	}
	if res := c.ask(t, "routines pause", map[string]any{"routine": "standup"}); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	for _, args := range []map[string]any{{"routine": "standup", "config": "/elsewhere"}, {"routine": "standup", "--config": "/elsewhere"}, {"routine": "standup", "source": "Go."}} {
		if res := c.ask(t, "routines show", args); res.ExitCode == 0 || !strings.Contains(res.Error, "unknown argument") {
			t.Errorf("%v: %+v", args, res)
		}
	}
	if res := c.ask(t, "routines show", map[string]any{"routine": "--config=/elsewhere"}); res.ExitCode == 0 || !strings.Contains(res.Error, "--config=/elsewhere") {
		t.Errorf("a positional argument was taken as a flag: %+v", res)
	}
	if res := c.ask(t, "routines logs", map[string]any{"routine": "standup", "out": "/tmp/x.zip"}); res.ExitCode == 0 || !strings.Contains(res.Error, "unknown argument") {
		t.Errorf("logs took --out: %+v", res)
	}
	if res := c.ask(t, "routines show", map[string]any{"routine": "homelab:standup"}); res.ExitCode == 0 || !strings.Contains(res.Error, "this core only") {
		t.Errorf("a remote's routine: %+v", res)
	}
	if res := c.ask(t, "runs", map[string]any{"routine": "../../elsewhere"}); res.ExitCode == 0 {
		t.Errorf("runs read outside the history: %+v", res)
	}
	if res := c.ask(t, "routines delete", map[string]any{"routine": "standup"}); res.ExitCode == 0 || !strings.Contains(res.Error, "doesn't run") {
		t.Errorf("%+v", res)
	}

	ro := startServe(t, cfg, true)
	if !ro.hello.ReadOnly {
		t.Fatal("hello doesn't say read-only")
	}
	if res := ro.ask(t, "routines resume", map[string]any{"routine": "standup"}); res.ExitCode == 0 {
		t.Errorf("read-only resumed: %+v", res)
	}
	if res := ro.ask(t, "routines show", map[string]any{"routine": "standup"}); res.ExitCode != 0 || !strings.Contains(string(res.Output), `"standup"`) {
		t.Errorf("%+v", res)
	}
}

func TestServeCommands(t *testing.T) {
	full := []string{"doctor", "hooks catch-up", "hooks dismiss", "hooks fire", "hooks list", "hooks logs", "hooks pause", "hooks resume", "hooks show",
		"notifications ack", "notifications list", "notifications open",
		"routines backfill", "routines catch-up", "routines dismiss", "routines list", "routines logs", "routines pause", "routines resume", "routines show",
		"run", "runs", "runs show", "start", "status", "stop", "watchers list", "watchers show"}
	readOnly := []string{"hooks list", "hooks show", "routines list", "routines show", "runs", "runs show", "status", "watchers list", "watchers show"}
	for _, ro := range []bool{false, true} {
		want := full
		if ro {
			want = readOnly
		}
		got := slices.Sorted(slices.Values(remote.Commands(ro)))
		if !slices.Equal(got, want) {
			t.Errorf("read-only %v serves %v", ro, got)
		}
		s := &autonomatorServer{root: NewRoot(nil)}
		tools, err := s.serveTools(got)
		if err != nil {
			t.Fatal(err)
		}
		for key, tool := range tools {
			if ro && !tool.ro {
				t.Errorf("read-only serves %s, which isn't read-only", key)
			}
		}
	}
}

func TestClientOverServe(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	serve := remote.Command{Path: exe, Args: []string{"--config", a.Layout.Config(), "serve"}, Env: []string{cliEnv + "=1"}}
	ctx := context.Background()
	if res, err := remote.Once(ctx, serve, "routines list", nil); err != nil || res.ExitCode != 0 || !strings.Contains(string(res.Output), `"standup"`) {
		t.Fatalf("%v %+v", err, res)
	}
	c, err := remote.Dial(ctx, serve)
	if err != nil {
		t.Fatal(err)
	}
	if c.Hello.App != product.Name || c.Hello.ReadOnly {
		t.Fatalf("%+v", c.Hello)
	}
	if res, err := c.Do(ctx, "routines pause", map[string]any{"routine": "standup"}); err != nil || res.ExitCode != 0 {
		t.Fatalf("%v %+v", err, res)
	}
	if err := runstatus.SetSetup(a.Layout.RunStatus(), []string{"Sign in to Slack"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	changed := false
	for m := range c.Events() {
		if changed = m.Type == "status" && len(m.Status.SetupLeft) == 1; changed {
			break
		}
	}
	if !changed {
		t.Fatalf("no status event: %v", c.Err())
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	<-c.Done()
}

func TestServeResumesOnlyTrusted(t *testing.T) {
	a, _ := enginetest.Fixture(t, map[string]string{"standup": "queue"}, nil)
	cfg := a.Layout.Config()
	if err := a.InitTrust(); err != nil {
		t.Fatal(err)
	}
	src := "---\nautonomator.outcome: {done: It went., nothingToDo: []}\n---\nGo.\n"
	if err := os.WriteFile(filepath.Join(a.Layout.Routines(), "fresh.prompt"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	c := startServe(t, cfg, false)
	if res := c.ask(t, "routines resume", map[string]any{"routine": "fresh"}); res.ExitCode == 0 ||
		!strings.Contains(res.Error+string(res.Output), "can't be resumed from another core") {
		t.Errorf("an untrusted routine was resumed through serve: %+v", res)
	}
	if res := c.ask(t, "routines resume", map[string]any{"routine": "standup"}); res.ExitCode != 0 {
		t.Errorf("a trusted routine wasn't resumed: %+v", res)
	}
	if out, err := cli(t, cfg, "routines", "resume", "fresh"); err != nil {
		t.Errorf("local resume: %v %s", err, out)
	}
}
