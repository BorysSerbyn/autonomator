package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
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

func noStatus() *runstatus.Status { return &runstatus.Status{SchemaVersion: runstatus.SchemaVersion} }

func neverJudged() uint64 { return 0 }

func fileNotes(path string) func() (*notifications.File, error) {
	return func() (*notifications.File, error) {
		f := &notifications.File{}
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return f, nil
		}
		if err == nil {
			err = json.Unmarshal(raw, f)
		}
		return f, err
	}
}

func changeNotes(t *testing.T, path string, change func(f *notifications.File) error) {
	t.Helper()
	f, err := fileNotes(path)()
	if err == nil {
		err = change(f)
	}
	if err == nil {
		err = atomicfile.WriteJSON(path, f)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func withDefaults(t *testing.T, srv *Server) *Server {
	t.Helper()
	if srv.Status == nil {
		srv.Status = noStatus
	}
	if srv.Judgements == nil {
		srv.Judgements = neverJudged
	}
	if srv.Notifications == nil {
		srv.Notifications = fileNotes(filepath.Join(t.TempDir(), "notifications.json"))
	}
	if srv.Poll == 0 {
		srv.Poll = 10 * time.Millisecond
	}
	if srv.Ping == 0 {
		srv.Ping = time.Hour
	}
	return srv
}

func startSession(t *testing.T, srv *Server) *client {
	t.Helper()
	withDefaults(t, srv)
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

var served = []string{"automations show", "streams show", "run", "automations logs", "runs", "runs show"}

func TestASession(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(dir, "notifications.json")
	var status atomic.Pointer[runstatus.Status]
	status.Store(&runstatus.Status{Nodes: []runstatus.Node{{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthOK, Idling: true}}}})
	var judged atomic.Uint64
	var listed atomic.Value
	listed.Store(`[]`)
	var ran []string
	var out string
	c := startSession(t, &Server{Status: status.Load, Judgements: judged.Load, Notifications: fileNotes(notes), Ping: 50 * time.Millisecond, Commands: served, FileCommands: []string{"automations logs"}, Lists: []string{"automations list"},
		Run: func(_ context.Context, command string, args map[string]any, extra []string) (Ran, error) {
			if command == "automations list" {
				return Ran{Stdout: []byte(listed.Load().(string))}, nil
			}
			ran = append(ran, command+" "+mustJSON(t, args)+" "+strings.Join(extra, " "))
			if command == "automations logs" {
				out = strings.TrimPrefix(extra[0], "--out=")
				return Ran{Stdout: []byte(`{"path":"x"}`)}, os.WriteFile(out, []byte("PK zip"), 0o600)
			}
			return Ran{Stdout: []byte(`[]`)}, nil
		}})
	h := c.next(t, "hello").Hello
	if h.Protocol != serve.Protocol || h.BundleID == "" || h.StartedAt.IsZero() {
		t.Fatalf("%+v", h)
	}
	if rows := c.next(t, "rows").Rows; string(rows["automations"]) != "[]" {
		t.Fatalf("its rows on connecting: %s", rows)
	}
	if st := c.next(t, "status").Status; len(st.Nodes) != 1 {
		t.Fatalf("its status on connecting: %+v", st)
	}
	ran = nil
	for _, cmd := range []string{"automations create", "update", "automations list --json", ""} {
		if res := c.ask(t, cmd, nil); res.ExitCode == 0 || !strings.Contains(res.Error, "doesn't run") {
			t.Errorf("ran %q: %+v", cmd, res)
		}
	}
	if len(ran) != 0 {
		t.Fatalf("ran refused commands: %v", ran)
	}
	c.ask(t, "streams show", map[string]any{"stream": "cal"})
	c.ask(t, "run", map[string]any{"routine": "h"})
	if res := c.ask(t, "automations logs", map[string]any{"routine": "standup"}); res.ExitCode != 0 || string(res.File) != "PK zip" {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Stat(filepath.Dir(out)); !os.IsNotExist(err) {
		t.Fatalf("the export is still there: %v", err)
	}
	if want := `streams show {"stream":"cal"} , run {"routine":"h"} `; strings.Join(ran[:2], ", ") != want {
		t.Fatalf("ran %q", strings.Join(ran[:2], ", "))
	}

	if _, err := io.WriteString(c.raw, "{not json\n"); err != nil {
		t.Fatal(err)
	}
	if res := c.next(t, "response").Response; res.ID != 0 || res.ExitCode == 0 || res.Error == "" {
		t.Fatalf("%+v", res)
	}

	if err := atomicfile.WriteJSON(notes, notifications.File{Notifications: []notifications.Standing{
		{Notification: notifications.Notification{ID: "a", At: time.Now(), Source: notifications.SourceRun, Title: "t", Body: "b", Acknowledge: true}, Waiting: true},
		{Notification: notifications.Notification{ID: "b", At: time.Now(), Source: notifications.SourceSystem, Title: "u"}},
	}}); err != nil {
		t.Fatal(err)
	}
	c.next(t, "notification")
	status.Store(&runstatus.Status{Nodes: []runstatus.Node{{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthError, Idling: true}}}})
	if st := c.next(t, "status").Status; st.Nodes[0].Status.Health != runstatus.HealthError {
		t.Fatalf("%+v", st)
	}
	listed.Store(`[{"name":"backup"}]`)
	judged.Add(1)
	if rows := c.next(t, "rows").Rows; string(rows["automations"]) != `[{"name":"backup"}]` {
		t.Fatalf("its rows after a judgement that left its status as it was: %s", rows)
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
	st := runstatus.Status{SchemaVersion: runstatus.SchemaVersion, Nodes: []runstatus.Node{{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthAttention, Idling: true},
		ProblemsBelow: []runstatus.Reason{{Target: runstatus.Target{Action: "show-notifications"}, Text: "Fix the build waits for me to acknowledge it", Health: runstatus.HealthAttention}}}}}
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
	c.next(t, "hello")
	for _, cmd := range []string{"run", "notifications list"} {
		if res := c.ask(t, cmd, nil); res.ExitCode == 0 || !strings.Contains(res.Error, "doesn't run") || ran != 0 {
			t.Errorf("ran %q: %+v", cmd, res)
		}
	}
	run := string(c.ask(t, "runs show", map[string]any{"id": "r/1"}).Output)
	status := string(c.ask(t, "status", nil).Output)
	failed := c.ask(t, "runs", map[string]any{"routine": "x"})
	if !strings.Contains(run, "Posted the report") || !strings.Contains(status, "waits for me to acknowledge it") || failed.ExitCode != 1 || failed.Error == "" {
		t.Fatalf("%s\n%s\n%+v", run, status, failed)
	}
	if strings.Contains(run+status+string(failed.Output), "secret") {
		t.Fatalf("a secret shown read-only:\n%s\n%s\n%s", run, status, failed.Output)
	}
}

func TestEveryNotificationStreams(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		notes := filepath.Join(t.TempDir(), "notifications.json")
		if err := atomicfile.WriteJSON(notes, notifications.File{Notifications: []notifications.Standing{
			{Notification: notifications.Notification{ID: "a", At: time.Now(), Source: notifications.SourceRun, Title: "Ana asked", Body: "in #team", Acknowledge: true}, Waiting: true},
			{Notification: notifications.Notification{ID: "b", At: time.Now(), Source: notifications.SourceSystem, Title: "standup failed"}},
		}}); err != nil {
			t.Fatal(err)
		}
		c := startSession(t, &Server{ReadOnly: readOnly, Notifications: fileNotes(notes)})
		c.next(t, "hello")
		if m := <-c.messages; m.Type != "replay" || len(m.Replay) != 2 || m.Replay[0].ID != "a" || m.Replay[1].ID != "b" || m.Replay[0].Title == "" {
			t.Fatalf("read-only %v, the replay: %+v", readOnly, m)
		}
		added := notifications.New(notifications.Notification{Source: notifications.SourceRun, Title: "PR reviewed"}, time.Now()).FiledAs("c")
		changeNotes(t, notes, func(f *notifications.File) error {
			f.Notifications = append(f.Notifications, notifications.Standing{Notification: added})
			return nil
		})
		if m := c.next(t, "notification"); m.Notification.ID != added.ID || m.Notification.Title != "PR reviewed" {
			t.Fatalf("read-only %v, a new one: %+v", readOnly, m)
		}
		changeNotes(t, notes, func(f *notifications.File) error {
			f.Notifications[0].Waiting = false
			return nil
		})
		if m := c.next(t, "notification"); m.Notification.ID != "a" || m.Notification.Waiting || !m.Notification.Acknowledged() || m.Notification.Body != "in #team" {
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

func TestASessionEndsOnceItsProgramIsReplacedAndNothingIsBeingAnswered(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "autono")
	put := func(version string) {
		t.Helper()
		if err := errors.Join(os.WriteFile(program+".new", []byte(version), 0o700), os.Rename(program+".new", program)); err != nil {
			t.Fatal(err)
		}
	}
	put("1")
	running, err := os.Stat(program)
	if err != nil {
		t.Fatal(err)
	}
	asked, answer := make(chan struct{}), make(chan struct{})
	c := startSession(t, &Server{Executable: program, Running: running, Commands: served, Run: func(context.Context, string, map[string]any, []string) (Ran, error) {
		close(asked)
		<-answer
		return Ran{Stdout: []byte(`"done"`)}, nil
	}})
	c.next(t, "hello")
	if err := c.conn.Send(serve.Request{ID: 1, Command: "run"}); err != nil {
		t.Fatal(err)
	}
	<-asked
	put("2")
	time.Sleep(50 * time.Millisecond)
	close(answer)
	if res := c.next(t, "response").Response; string(res.Output) != `"done"` {
		t.Fatalf("what it was asked before: %+v", res)
	}
	c.next(t, "replaced")
	select {
	case err := <-c.ended:
		c.ended <- err
	case <-time.After(5 * time.Second):
		t.Fatal("it goes on: whoever follows this core goes on reading it through the version before")
	}
}

func TestWhatWasKeptBeforeTheDaemonAnsweredIsReplayedNotSentAsNew(t *testing.T) {
	var answering atomic.Bool
	kept := notifications.Standing{Notification: notifications.Notification{ID: "old", At: time.Now().Add(-time.Hour), Source: notifications.SourceSystem, Title: "standup failed"}}
	c := startSession(t, &Server{Notifications: func() (*notifications.File, error) {
		if !answering.Load() {
			return nil, errors.New("the daemon isn't running")
		}
		return &notifications.File{Notifications: []notifications.Standing{kept}}, nil
	}})
	c.next(t, "hello")
	time.Sleep(50 * time.Millisecond)
	answering.Store(true)
	for deadline := time.After(5 * time.Second); ; {
		select {
		case m := <-c.messages:
			switch {
			case m.Type == "notification" && m.Notification.ID == kept.ID:
				t.Fatal("one the core kept before the session started came as new: every follower pops it up, pushes it or prints it")
			case m.Type == "replay" && slices.ContainsFunc(m.Replay, func(n notifications.Standing) bool { return n.ID == kept.ID }):
				return
			}
		case <-deadline:
			t.Fatal("never replayed")
		}
	}
}

func TestASessionEndsWithItsInputThoughNothingReadsWhatItSends(t *testing.T) {
	in, asking := io.Pipe()
	reading, out := io.Pipe()
	defer func() { _ = reading.Close() }()
	ended := make(chan error, 1)
	srv := withDefaults(t, &Server{})
	srv.In, srv.Out = in, out
	go func() { ended <- srv.Serve(context.Background()) }()
	var hello Message
	if err := serve.NewConn(reading, asking, serve.MaxMessage).Receive(&hello); err != nil || hello.Type != "hello" {
		t.Fatalf("%v %+v", err, hello)
	}
	_ = asking.Close()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it's still sending")
	}
}
