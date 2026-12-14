package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type client struct {
	conn     *serve.Conn
	raw      io.WriteCloser
	messages chan Message
	nextID   int
	ended    chan error
}

func startSession(t *testing.T, srv *Server) *client {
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
	srv.In, srv.Out = fromClient, toClient
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ctx)
		_ = toClient.Close()
	}()
	c := &client{conn: serve.NewConn(fromServer, toServer, serve.MaxMessage), raw: toServer, messages: make(chan Message, 100)}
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
	c.ended = done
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
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m := <-c.messages:
			if m.Type == kind {
				return m
			}
		case <-deadline:
			t.Fatalf("no %s", kind)
		}
	}
}

func (c *client) ask(t *testing.T, command string, args map[string]any) serve.Response {
	t.Helper()
	c.nextID++
	if err := c.conn.Send(serve.Request{ID: c.nextID, Command: command, Args: args}); err != nil {
		t.Fatal(err)
	}
	res := *c.next(t, "response").Response
	if res.ID != c.nextID {
		t.Fatalf("answered %d, asked %d", res.ID, c.nextID)
	}
	return res
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var served = []string{"status", "automations list", "automations show", "streams show", "run", "automations logs", "runs", "runs show"}

func TestASession(t *testing.T) {
	dir := t.TempDir()
	status, notes := filepath.Join(dir, "run-status.json"), filepath.Join(dir, "notifications.json")
	if err := runstatus.Heartbeat(status, time.Now(), 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	var ran []string
	var out string
	st := runstatus.Status{SchemaVersion: runstatus.SchemaVersion, Health: runstatus.HealthError,
		Remotes: []runstatus.Remote{{Name: "homelab", State: runstatus.RemoteUnreachable}}}
	c := startSession(t, &Server{RunStatus: status, Notifications: notes, Ping: 50 * time.Millisecond, Commands: served, FileCommands: []string{"automations logs"},
		Run: func(_ context.Context, command string, args map[string]any, extra []string) (Ran, error) {
			ran = append(ran, command+" "+mustJSON(t, args)+" "+strings.Join(extra, " "))
			switch command {
			case "status":
				return Ran{Stdout: []byte(mustJSON(t, st))}, nil
			case "automations logs":
				out = strings.TrimPrefix(extra[0], "--out=")
				return Ran{Stdout: []byte(`{"path":"x"}`)}, os.WriteFile(out, []byte("PK zip"), 0o600)
			}
			return Ran{Stdout: []byte(`[]`)}, nil
		}})
	h := c.next(t, "hello").Hello
	if h.Protocol != serve.Protocol || h.ReadOnly || !h.SchedulerAlive || h.BundleID == "" || h.StartedAt.IsZero() {
		t.Fatalf("%+v", h)
	}
	for _, cmd := range []string{"automations create", "update", "automations list --json", ""} {
		if res := c.ask(t, cmd, nil); res.ExitCode == 0 || !strings.Contains(res.Error, "doesn't run") {
			t.Errorf("ran %q: %+v", cmd, res)
		}
	}
	if len(ran) != 0 {
		t.Fatalf("ran refused commands: %v", ran)
	}
	if res := c.ask(t, "automations list", nil); res.ExitCode != 0 || string(res.Output) != "[]" {
		t.Fatalf("%+v", res)
	}
	c.ask(t, "streams show", map[string]any{"stream": "cal"})
	c.ask(t, "run", map[string]any{"routine": "h"})
	var got runstatus.Status
	if err := json.Unmarshal(c.ask(t, "status", nil).Output, &got); err != nil || len(got.Remotes) != 0 || got.Health != runstatus.HealthNone {
		t.Fatalf("another core's status answered: %+v %v", got, err)
	}
	if res := c.ask(t, "automations logs", map[string]any{"routine": "standup"}); res.ExitCode != 0 || string(res.File) != "PK zip" {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Stat(filepath.Dir(out)); !os.IsNotExist(err) {
		t.Fatalf("the export is still there: %v", err)
	}
	if want := `automations list null , streams show {"stream":"cal"} , run {"routine":"h"} , status null `; strings.Join(ran[:4], ", ") != want {
		t.Fatalf("ran %q", strings.Join(ran[:4], ", "))
	}

	if _, err := io.WriteString(c.raw, "{not json\n"); err != nil {
		t.Fatal(err)
	}
	if res := c.next(t, "response").Response; res.ID != 0 || res.ExitCode == 0 || res.Error == "" {
		t.Fatalf("%+v", res)
	}

	if err := atomicfile.WriteJSON(notes, notifications.File{SchemaVersion: notifications.SchemaVersion, Notifications: []notifications.Notification{
		{ID: "a", At: time.Now(), Source: notifications.SourceRun, Title: "t", Body: "b", Acknowledge: true},
		{ID: "b", At: time.Now(), Source: notifications.SourceSystem, Title: "u"},
	}}); err != nil {
		t.Fatal(err)
	}
	c.next(t, "notification")
	var w notifications.Window
	if res := c.ask(t, serve.WindowCommand, nil); json.Unmarshal(res.Output, &w) != nil || w.Count != 2 || w.Waiting != 1 {
		t.Fatalf("window: %+v", res)
	}
	if err := runstatus.SetSetup(status, []string{"Sign in to Slack"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if st := c.next(t, "status").Status; len(st.SetupLeft) != 1 {
		t.Fatalf("%+v", st)
	}
	if alive := c.next(t, "scheduler").SchedulerAlive; alive == nil || *alive {
		t.Fatal("the heartbeat lapsed")
	}
	c.next(t, "ping")

	go func() {
		_, _ = io.WriteString(c.raw, `{"id":1,"command":"`+strings.Repeat("x", serve.MaxRequest)+"\"}\n")
	}()
	if err := <-c.ended; err == nil || !errors.Is(err, serve.ErrTooBig) {
		t.Fatalf("an oversize request: %v", err)
	}
	c.ended <- nil
}

func TestAReadOnlySessionShowsNoSecrets(t *testing.T) {
	e := history.Entry{Run: runstatus.Run{ID: "r/1", Hook: "r", Outcome: runstatus.OutcomeSuccess}, Inputs: map[string]any{"since": "secret input"}, Result: &llm.Result{Text: "Posted the report", Evidence: "secret evidence", Calls: []llm.Call{{Tool: "secret_call"}}}}
	st := runstatus.Status{SchemaVersion: runstatus.SchemaVersion, PendingAcknowledgements: 1, Waiting: []runstatus.Waiting{{ID: "n1", Title: "Fix the build"}}}
	answers := map[string]Ran{
		"runs show": {Stdout: []byte(mustJSON(t, e))},
		"status":    {Stdout: []byte(mustJSON(t, st))},
		"runs":      {Stdout: []byte(`{"error": "secret failure"}`), Stderr: "Error: no such routine", ExitCode: 1},
	}
	ran := 0
	c := startSession(t, &Server{ReadOnly: true, Commands: []string{"status", "runs", "runs show"}, Run: func(_ context.Context, command string, _ map[string]any, _ []string) (Ran, error) {
		ran++
		return answers[command], nil
	}})
	if !c.next(t, "hello").Hello.ReadOnly {
		t.Fatal("not read-only")
	}
	for _, cmd := range []string{"run", "notifications list"} {
		if res := c.ask(t, cmd, nil); res.ExitCode == 0 || !strings.Contains(res.Error, "doesn't run") || ran != 0 {
			t.Errorf("ran %q: %+v", cmd, res)
		}
	}
	run := string(c.ask(t, "runs show", map[string]any{"id": "r/1"}).Output)
	status := string(c.ask(t, "status", nil).Output)
	failed := c.ask(t, "runs", map[string]any{"routine": "x"})
	if !strings.Contains(run, "Posted the report") || !strings.Contains(status, "Needs acknowledgement") || failed.ExitCode != 1 || failed.Error == "" {
		t.Fatalf("%s\n%s\n%+v", run, status, failed)
	}
	if strings.Contains(run+status+string(failed.Output), "secret") {
		t.Fatalf("a secret shown read-only:\n%s\n%s\n%s", run, status, failed.Output)
	}
}

func TestEveryNotificationStreams(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		notes := filepath.Join(t.TempDir(), "notifications.json")
		if err := atomicfile.WriteJSON(notes, notifications.File{SchemaVersion: notifications.SchemaVersion, Notifications: []notifications.Notification{
			{ID: "a", At: time.Now(), Source: notifications.SourceRun, Title: "Ana asked", Body: "in #team", Acknowledge: true},
			{ID: "b", At: time.Now(), Source: notifications.SourceSystem, Title: "standup failed"},
		}}); err != nil {
			t.Fatal(err)
		}
		c := startSession(t, &Server{ReadOnly: readOnly, Notifications: notes})
		if h := c.next(t, "hello").Hello; h.Revision != serve.Revision {
			t.Fatalf("%+v", h)
		}
		for _, id := range []string{"a", "b"} {
			if m := c.next(t, "notification"); !m.Replayed || m.Notification == nil || m.Notification.ID != id || m.Notification.Title == "" {
				t.Fatalf("read-only %v, replayed %s: %+v", readOnly, id, m)
			}
		}
		added, err := notifications.Add(notes, notifications.Notification{Source: notifications.SourceRun, Title: "PR reviewed"}, time.Now, notifications.DefaultKeep)
		if err != nil {
			t.Fatal(err)
		}
		if m := c.next(t, "notification"); m.Replayed || m.Notification.ID != added.ID || m.Notification.Title != "PR reviewed" {
			t.Fatalf("read-only %v, a new one: %+v", readOnly, m)
		}
		if _, err := notifications.Acknowledge(notes, []string{"a"}, false, time.Now()); err != nil {
			t.Fatal(err)
		}
		if m := c.next(t, "notification"); m.Replayed || m.Notification.ID != "a" || m.Notification.AcknowledgedAt == nil || m.Notification.Body != "in #team" {
			t.Fatalf("read-only %v, acknowledged: %+v", readOnly, m)
		}
	}
}

func TestDisconnectStopsTheCommand(t *testing.T) {
	stopped := make(chan struct{})
	c := startSession(t, &Server{Commands: served, Run: func(ctx context.Context, _ string, _ map[string]any, _ []string) (Ran, error) {
		<-ctx.Done()
		close(stopped)
		return Ran{}, ctx.Err()
	}})
	c.next(t, "hello")
	if err := c.conn.Send(serve.Request{ID: 1, Command: "automations logs", Args: map[string]any{"routine": "r"}}); err != nil {
		t.Fatal(err)
	}
	_ = c.raw.Close()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the command went on after the session ended")
	}
}
