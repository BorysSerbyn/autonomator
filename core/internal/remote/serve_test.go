package remote

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type client struct {
	conn     *Conn
	messages chan Message
	nextID   int
}

func serve(t *testing.T, srv *Server) *client {
	t.Helper()
	dir := t.TempDir()
	if srv.RunStatus == "" {
		srv.RunStatus = filepath.Join(dir, "run-status.json")
	}
	if srv.Notifications == "" {
		srv.Notifications = filepath.Join(dir, "notifications.json")
	}
	if srv.Poll == 0 {
		srv.Poll = 10 * time.Millisecond
	}
	if srv.Ping == 0 {
		srv.Ping = time.Hour
	}
	fromServer, toClient := io.Pipe()
	fromClient, toServer := io.Pipe()
	srv.Conn = NewConn(fromClient, toClient)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ctx)
		_ = toClient.Close()
	}()
	c := &client{conn: NewConn(fromServer, toServer), messages: make(chan Message, 100)}
	go func() {
		for {
			var m Message
			if err := c.conn.Receive(&m); err != nil {
				close(c.messages)
				return
			}
			c.messages <- m
		}
	}()
	t.Cleanup(func() {
		_ = toServer.Close()
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
	})
	return c
}

func (c *client) next(t *testing.T, kind string) Message {
	t.Helper()
	select {
	case m := <-c.messages:
		if m.Type != kind {
			t.Fatalf("got %s, want %s: %+v", m.Type, kind, m)
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatalf("no %s", kind)
	}
	return Message{}
}

func (c *client) quiet(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case m := <-c.messages:
		t.Fatalf("unexpected %s: %+v", m.Type, m)
	case <-time.After(d):
	}
}

func (c *client) ask(t *testing.T, command string, args map[string]any) Response {
	t.Helper()
	c.nextID++
	if err := c.conn.Send(Request{ID: c.nextID, Command: command, Args: args}); err != nil {
		t.Fatal(err)
	}
	res := c.next(t, "response").Response
	if res.ID != c.nextID {
		t.Fatalf("answered %d, asked %d", res.ID, c.nextID)
	}
	return *res
}

func answering(stdout string) func(context.Context, string, map[string]any, []string) (Ran, error) {
	return func(context.Context, string, map[string]any, []string) (Ran, error) {
		return Ran{Stdout: []byte(stdout)}, nil
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHelloAndRefusals(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		ran := 0
		c := serve(t, &Server{ReadOnly: readOnly, Run: func(context.Context, string, map[string]any, []string) (Ran, error) {
			ran++
			return Ran{Stdout: []byte(`[]`)}, nil
		}})
		h := c.next(t, "hello").Hello
		if h.Protocol != Protocol || h.ReadOnly != readOnly || h.SchedulerAlive || h.BundleID == "" || h.StartedAt.IsZero() {
			t.Fatalf("%+v", h)
		}
		refused := []string{"routines create", "settings set", "run", "routines list --json", ""}
		if readOnly {
			refused = append(refused, "start", "stop", "notifications list", "routines logs", "doctor", "hooks fire")
		}
		for _, cmd := range refused {
			if res := c.ask(t, cmd, nil); res.ExitCode == 0 || !strings.Contains(res.Error, "doesn't run") {
				t.Errorf("read-only %v ran %q: %+v", readOnly, cmd, res)
			}
		}
		if ran != 0 {
			t.Fatalf("ran %d refused commands", ran)
		}
		if res := c.ask(t, "routines list", nil); res.ExitCode != 0 || string(res.Output) != "[]" || ran != 1 {
			t.Fatalf("%+v", res)
		}
	}
}

func TestStatusAnswerIsItsOwn(t *testing.T) {
	st := runstatus.Status{SchemaVersion: runstatus.SchemaVersion, Health: runstatus.HealthError,
		Remotes: []runstatus.Remote{{Name: "homelab", State: runstatus.RemoteUnreachable}}}
	c := serve(t, &Server{Run: answering(mustJSON(t, st))})
	c.next(t, "hello")
	var got runstatus.Status
	if err := json.Unmarshal(c.ask(t, "status", nil).Output, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Remotes) != 0 || got.Health != runstatus.HealthNone {
		t.Fatalf("%+v", got)
	}
}

func TestReadOnlyRunHasNoDetail(t *testing.T) {
	e := history.Entry{ID: "r/1", Routine: "r", Folder: "/home/me/work", SessionID: "s1", Outcome: runstatus.OutcomeSuccess,
		Result:  &agent.Result{Text: "Posted the report", PromptSource: "/home/me/r.prompt", Calls: []agent.Call{{Tool: "slack_send_message"}}, Writes: []agent.Write{{Tool: "slack_send_message"}}},
		Program: &programs.Execution{ExitCode: 0, Summary: "Copied", Output: "secret log"}}
	raw := mustJSON(t, e)
	for _, readOnly := range []bool{false, true} {
		c := serve(t, &Server{ReadOnly: readOnly, Run: answering(raw)})
		c.next(t, "hello")
		out := string(c.ask(t, "runs show", map[string]any{"id": "r/1"}).Output)
		stripped := !strings.Contains(out, "slack_send_message") && !strings.Contains(out, "secret log") &&
			!strings.Contains(out, "/home/me") && !strings.Contains(out, "s1")
		if stripped != readOnly || !strings.Contains(out, "Posted the report") || !strings.Contains(out, "Copied") {
			t.Fatalf("read-only %v: %s", readOnly, out)
		}
	}
}

func TestLogsComeBackAsBytes(t *testing.T) {
	var out string
	c := serve(t, &Server{Run: func(_ context.Context, command string, _ map[string]any, extra []string) (Ran, error) {
		if command != "routines logs" || len(extra) != 1 || !strings.HasPrefix(extra[0], "--out=") {
			t.Errorf("%s %v", command, extra)
			return Ran{ExitCode: 1}, nil
		}
		out = strings.TrimPrefix(extra[0], "--out=")
		return Ran{Stdout: []byte(`{"path":"x"}`)}, os.WriteFile(out, []byte("PK zip"), 0o600)
	}})
	c.next(t, "hello")
	res := c.ask(t, "routines logs", map[string]any{"routine": "standup"})
	if res.ExitCode != 0 || string(res.File) != "PK zip" {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Stat(filepath.Dir(out)); !os.IsNotExist(err) {
		t.Fatalf("the export is still there: %v", err)
	}
}

func TestEvents(t *testing.T) {
	dir := t.TempDir()
	status, notes := filepath.Join(dir, "run-status.json"), filepath.Join(dir, "notifications.json")
	now := time.Now()
	if err := runstatus.SetRemotes(status, nil, now); err != nil {
		t.Fatal(err)
	}
	if err := runstatus.Heartbeat(status, now, 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	old := notifications.Notification{ID: "old", At: now, Kind: notifications.KindApp, Title: "Before"}
	if err := atomicfile.WriteJSON(notes, notifications.File{SchemaVersion: notifications.SchemaVersion, Notifications: []notifications.Notification{old}}); err != nil {
		t.Fatal(err)
	}
	c := serve(t, &Server{RunStatus: status, Notifications: notes})
	if !c.next(t, "hello").Hello.SchedulerAlive {
		t.Fatal("the scheduler's heartbeat holds")
	}
	for range 3 {
		if err := runstatus.Heartbeat(status, time.Now(), 300*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		c.quiet(t, 50*time.Millisecond)
	}
	if alive := c.next(t, "scheduler").SchedulerAlive; alive == nil || *alive {
		t.Fatalf("the heartbeat stopped: %v", alive)
	}
	if err := runstatus.SetRemotes(status, []runstatus.Remote{{Name: "homelab", State: runstatus.RemoteUnreachable}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	c.quiet(t, 100*time.Millisecond)
	if err := runstatus.SetSetup(status, []string{"Sign in to Slack"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if st := c.next(t, "status").Status; len(st.SetupLeft) != 1 || len(st.Remotes) != 0 {
		t.Fatalf("%+v", st)
	}
	c.quiet(t, 100*time.Millisecond)
	fresh := notifications.Notification{ID: "new", At: time.Now(), Kind: notifications.KindApp, Title: "After"}
	if err := atomicfile.WriteJSON(notes, notifications.File{SchemaVersion: notifications.SchemaVersion, Notifications: []notifications.Notification{fresh, old}}); err != nil {
		t.Fatal(err)
	}
	if n := c.next(t, "notification").Notification; n.ID != "new" {
		t.Fatalf("%+v", n)
	}
	c.quiet(t, 100*time.Millisecond)
}

func TestPing(t *testing.T) {
	c := serve(t, &Server{Ping: 20 * time.Millisecond})
	c.next(t, "hello")
	c.next(t, "ping")
	c.next(t, "ping")
}
