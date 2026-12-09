package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type client struct {
	conn     *Conn
	raw      io.WriteCloser
	messages chan Message
	nextID   int
	ended    chan error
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
	srv.In, srv.Out = fromClient, toClient
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve(ctx)
		_ = toClient.Close()
	}()
	c := &client{conn: NewConn(fromServer, toServer), raw: toServer, messages: make(chan Message, 100)}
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

func (c *client) ask(t *testing.T, command string, args map[string]any) Response {
	t.Helper()
	c.nextID++
	if err := c.conn.Send(Request{ID: c.nextID, Command: command, Args: args}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m := <-c.messages:
			if m.Type != "response" {
				continue
			}
			if m.Response.ID != c.nextID {
				t.Fatalf("answered %d, asked %d", m.Response.ID, c.nextID)
			}
			return *m.Response
		case <-deadline:
			t.Fatal("no response")
		}
	}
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
		refused := []string{"routines create", "settings set", "update", "routines list --json", ""}
		if readOnly {
			refused = append(refused, "run", "start", "stop", "notifications list", "routines logs", "doctor", "hooks fire")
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

func TestStreamsAnswerTheirFormerNames(t *testing.T) {
	var ran []string
	c := serve(t, &Server{ReadOnly: true, Run: func(_ context.Context, command string, args map[string]any, _ []string) (Ran, error) {
		b, _ := json.Marshal(args)
		ran = append(ran, command+" "+string(b))
		return Ran{Stdout: []byte(`[]`)}, nil
	}})
	c.next(t, "hello")
	for _, ask := range []struct {
		command string
		args    map[string]any
	}{{"watchers list", nil}, {"watchers show", map[string]any{"watcher": "cal"}}, {"streams show", map[string]any{"stream": "cal"}}} {
		if res := c.ask(t, ask.command, ask.args); res.ExitCode != 0 {
			t.Errorf("%s: %+v", ask.command, res)
		}
	}
	if strings.Join(ran, ", ") != `streams list null, streams show {"stream":"cal"}, streams show {"stream":"cal"}` {
		t.Fatalf("ran %v", ran)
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

func TestReadOnlyAnswers(t *testing.T) {
	e := history.Entry{ID: "r/1", Routine: "r", Folder: "/home/me/work", Outcome: runstatus.OutcomeSuccess,
		Inputs: map[string]any{"since": "secret input"},
		Events: []occurrence.Observed{{ID: "1", Type: "mail", Data: map[string]any{"from": "secret event"}}},
		Result: &llm.Result{Text: "Posted the report", Evidence: "secret evidence", Output: "secret output",
			Calls: []llm.Call{{Tool: "secret_call"}}, Writes: []llm.Write{{Tool: "secret_write"}}},
		Program: &programs.Execution{Summary: "Copied", Output: "secret log"}}
	st := runstatus.Status{SchemaVersion: runstatus.SchemaVersion, PendingAcknowledgements: 1,
		Waiting: []runstatus.Waiting{{ID: "n1", Title: "secret waiting"}}}
	for _, readOnly := range []bool{false, true} {
		answers := map[string]Ran{
			"runs show": {Stdout: []byte(mustJSON(t, e))},
			"status":    {Stdout: []byte(mustJSON(t, st))},
			"runs":      {Stdout: []byte(`{"error": "secret failure"}`), Stderr: "Error: no such routine", ExitCode: 1},
		}
		c := serve(t, &Server{ReadOnly: readOnly, Run: func(_ context.Context, command string, _ map[string]any, _ []string) (Ran, error) {
			return answers[command], nil
		}})
		c.next(t, "hello")
		run := string(c.ask(t, "runs show", map[string]any{"id": "r/1"}).Output)
		if !strings.Contains(run, "Posted the report") || !strings.Contains(run, "Copied") || strings.Contains(run, "secret") != !readOnly {
			t.Errorf("read-only %v: %s", readOnly, run)
		}
		status := string(c.ask(t, "status", nil).Output)
		if strings.Contains(status, "secret waiting") != !readOnly || !strings.Contains(status, `"health":"attention"`) ||
			!strings.Contains(status, "Needs acknowledgement") {
			t.Errorf("read-only %v: %s", readOnly, status)
		}
		failed := c.ask(t, "runs", map[string]any{"routine": "x"})
		if failed.ExitCode != 1 || failed.Error == "" || strings.Contains(string(failed.Output), "secret") != !readOnly {
			t.Errorf("read-only %v: %+v", readOnly, failed)
		}
	}
}

func TestExtraFlags(t *testing.T) {
	var out string
	c := serve(t, &Server{Run: func(_ context.Context, command string, _ map[string]any, extra []string) (Ran, error) {
		switch command {
		case "hooks fire":
			if len(extra) != 1 || extra[0] != "--detach" {
				t.Errorf("fire: %v", extra)
			}
			return Ran{Stdout: []byte(`{}`)}, nil
		case "routines logs":
			if len(extra) != 1 || !strings.HasPrefix(extra[0], "--out=") {
				t.Errorf("logs: %v", extra)
				return Ran{ExitCode: 1}, nil
			}
			out = strings.TrimPrefix(extra[0], "--out=")
			return Ran{Stdout: []byte(`{"path":"x"}`)}, os.WriteFile(out, []byte("PK zip"), 0o600)
		}
		if len(extra) != 0 {
			t.Errorf("%s: %v", command, extra)
		}
		return Ran{Stdout: []byte(`{}`)}, nil
	}})
	c.next(t, "hello")
	c.ask(t, "hooks fire", map[string]any{"hook": "h"})
	c.ask(t, "stop", map[string]any{"routine": "r"})
	res := c.ask(t, "routines logs", map[string]any{"routine": "standup"})
	if res.ExitCode != 0 || string(res.File) != "PK zip" {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Stat(filepath.Dir(out)); !os.IsNotExist(err) {
		t.Fatalf("the export is still there: %v", err)
	}
}

func TestBadLines(t *testing.T) {
	c := serve(t, &Server{Run: answering(`[]`)})
	c.next(t, "hello")
	if _, err := io.WriteString(c.raw, "{not json\n"); err != nil {
		t.Fatal(err)
	}
	if res := c.next(t, "response").Response; res.ID != 0 || res.ExitCode == 0 || res.Error == "" {
		t.Fatalf("%+v", res)
	}
	if res := c.ask(t, "routines list", nil); res.ExitCode != 0 {
		t.Fatalf("the session didn't go on: %+v", res)
	}
	go func() { _, _ = io.WriteString(c.raw, `{"id":1,"command":"`+strings.Repeat("x", maxRequest)+"\"}\n") }()
	if err := <-c.ended; err == nil || !errors.Is(err, ErrTooBig) {
		t.Fatalf("an oversize request: %v", err)
	}
	c.ended <- nil
}

func TestDisconnectStopsTheCommand(t *testing.T) {
	stopped := make(chan struct{})
	c := serve(t, &Server{Run: func(ctx context.Context, _ string, _ map[string]any, _ []string) (Ran, error) {
		<-ctx.Done()
		close(stopped)
		return Ran{}, ctx.Err()
	}})
	c.next(t, "hello")
	if err := c.conn.Send(Request{ID: 1, Command: "routines logs", Args: map[string]any{"routine": "r"}}); err != nil {
		t.Fatal(err)
	}
	_ = c.raw.Close()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the command went on after the session ended")
	}
}

func TestEvents(t *testing.T) {
	dir := t.TempDir()
	status, notes := filepath.Join(dir, "run-status.json"), filepath.Join(dir, "notifications.json")
	t0 := time.Now()
	write := func(ns ...notifications.Notification) {
		t.Helper()
		if err := atomicfile.WriteJSON(notes, notifications.File{SchemaVersion: notifications.SchemaVersion, Notifications: ns}); err != nil {
			t.Fatal(err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	types := func(msgs []Message) string {
		var out []string
		for _, m := range msgs {
			out = append(out, m.Type)
		}
		return strings.Join(out, " ")
	}
	before := notifications.Notification{ID: "before", At: t0.Add(-time.Second), Kind: notifications.KindApp}
	raced := notifications.Notification{ID: "raced", At: t0.Add(time.Millisecond), Kind: notifications.KindApp}
	must(runstatus.Heartbeat(status, t0, time.Minute))
	write(before, raced)
	for _, readOnly := range []bool{false, true} {
		s := &Server{RunStatus: status, Notifications: notes, ReadOnly: readOnly}
		w := s.start(t0)
		if !w.alive {
			t.Fatal("the heartbeat holds")
		}
		if got := types(s.changes(w, t0)); got != "" {
			t.Errorf("read-only %v, at the start: %q", readOnly, got)
		}
		must(runstatus.Heartbeat(status, t0.Add(time.Second), time.Minute))
		if got := types(s.changes(w, t0.Add(time.Second))); got != "" {
			t.Errorf("a heartbeat: %q", got)
		}
		if got := types(s.changes(w, t0.Add(2*time.Minute))); got != "scheduler" || w.alive {
			t.Errorf("the heartbeat lapsed: %q", got)
		}
		must(runstatus.SetRemotes(status, []runstatus.Remote{{Name: "homelab", State: runstatus.RemoteUnreachable}}, t0))
		if got := types(s.changes(w, t0.Add(2*time.Minute))); got != "" {
			t.Errorf("a remote changed: %q", got)
		}
		must(runstatus.SetSetup(status, []string{"Sign in to Slack"}, t0))
		msgs := s.changes(w, t0.Add(2*time.Minute))
		if got := types(msgs); got != "status" || len(msgs[0].Status.SetupLeft) != 1 || len(msgs[0].Status.Remotes) != 0 {
			t.Errorf("setup changed: %q %+v", got, msgs)
		}
		must(runstatus.SetSetup(status, nil, t0))
		s.changes(w, t0)
		if !readOnly {
			notified := func(what string, change func()) {
				t.Helper()
				change()
				if got := types(s.changes(w, t0)); got != "notification" {
					t.Errorf("%s: %q", what, got)
				}
				if got := types(s.changes(w, t0)); got != "" {
					t.Errorf("%s, then nothing: %q", what, got)
				}
			}
			waits := notifications.Notification{ID: "waits", At: t0, Kind: notifications.KindRun, Acknowledge: true}
			older := notifications.Notification{ID: "older", At: t0.Add(-time.Hour), Kind: notifications.KindApp}
			notified("one written later with an earlier time", func() { write(before, raced, waits, older) })
			now := t0
			acked := waits
			acked.AcknowledgedAt = &now
			fresh := notifications.Notification{ID: "fresh", At: t0, Kind: notifications.KindRun, Acknowledge: true}
			notified("an acknowledgement and a new one waiting at once", func() { write(before, raced, acked, older, fresh) })
			notified("pruned", func() { write(raced, acked, fresh) })
			write(raced, acked, fresh, notifications.Notification{ID: "setup", At: t0, Kind: notifications.KindApp, Setup: true})
			if got := types(s.changes(w, t0)); got != "" {
				t.Errorf("a setup notification: %q", got)
			}
			notified("unreadable", func() { must(os.WriteFile(notes, []byte("{"), 0o600)) })
			write(before, raced)
		}
	}
}

func TestWindowAnswer(t *testing.T) {
	notes := filepath.Join(t.TempDir(), "notifications.json")
	t0 := time.Now()
	f := notifications.File{SchemaVersion: notifications.SchemaVersion}
	for i := range 130 {
		f.Notifications = append(f.Notifications, notifications.Notification{ID: fmt.Sprint(i), At: t0.Add(time.Duration(i) * time.Second), Kind: notifications.KindRun, Title: "t", Body: "b", Acknowledge: i < 60})
	}
	f.Notifications = append(f.Notifications, notifications.Notification{ID: "setup", At: t0.Add(time.Hour), Kind: notifications.KindApp, Setup: true})
	if err := atomicfile.WriteJSON(notes, f); err != nil {
		t.Fatal(err)
	}
	c := serve(t, &Server{Notifications: notes, Run: answering(`[]`)})
	c.next(t, "hello")
	res := c.ask(t, WindowCommand, nil)
	var w notifications.Window
	if err := json.Unmarshal(res.Output, &w); err != nil || res.ExitCode != 0 {
		t.Fatalf("%v %+v", err, res)
	}
	if w.Count != 130 || w.Waiting != 60 || len(w.Notifications) != 100 || w.Notifications[0].ID != "0" || w.Notifications[99].ID != "129" {
		t.Fatalf("%d %d %d", w.Count, w.Waiting, len(w.Notifications))
	}
	if err := os.WriteFile(notes, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := c.ask(t, WindowCommand, nil); res.ExitCode == 0 || res.Error == "" {
		t.Fatalf("an unreadable file: %+v", res)
	}
	ro := serve(t, &Server{Notifications: notes, ReadOnly: true, Run: answering(`[]`)})
	ro.next(t, "hello")
	if res := ro.ask(t, WindowCommand, nil); res.ExitCode == 0 || !strings.Contains(res.Error, "doesn't run") {
		t.Fatalf("read-only: %+v", res)
	}
}

func TestEventsOverTheSession(t *testing.T) {
	dir := t.TempDir()
	status := filepath.Join(dir, "run-status.json")
	c := serve(t, &Server{RunStatus: status})
	c.next(t, "hello")
	if err := runstatus.SetSetup(status, []string{"Sign in to Slack"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if st := c.next(t, "status").Status; len(st.SetupLeft) != 1 {
		t.Fatalf("%+v", st)
	}
}

func TestPing(t *testing.T) {
	c := serve(t, &Server{Ping: 20 * time.Millisecond})
	c.next(t, "hello")
	c.next(t, "ping")
	c.next(t, "ping")
}
