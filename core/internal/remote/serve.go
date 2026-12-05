package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/agent"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var fullCommands = []string{
	"status",
	"routines list", "routines show", "routines pause", "routines resume", "routines logs",
	"hooks list", "hooks show", "hooks pause", "hooks resume", "hooks fire", "hooks logs",
	"watchers list", "watchers show",
	"runs", "runs show",
	"notifications list", "notifications ack", "notifications open",
	"start", "stop",
}

var readOnlyCommands = []string{
	"status",
	"routines list", "routines show",
	"hooks list", "hooks show",
	"watchers list", "watchers show",
	"runs", "runs show",
}

var fileCommands = []string{"routines logs", "hooks logs"}

// Commands are the CLI commands serve runs, by path.
func Commands(readOnly bool) []string {
	if readOnly {
		return readOnlyCommands
	}
	return fullCommands
}

// Ran is how a command run for a request went.
type Ran struct {
	Stdout   []byte
	Stderr   string
	ExitCode int
}

// Server is serve's side of a session.
type Server struct {
	Conn          *Conn
	RunStatus     string
	Notifications string
	ReadOnly      bool
	Poll, Ping    time.Duration
	Run           func(ctx context.Context, command string, args map[string]any, extra []string) (Ran, error)
}

type watched struct {
	status []byte
	alive  bool
	seen   map[string]bool
}

// Serve says hello, then answers requests in order and sends events, until
// the client goes away or ctx ends.
func (s *Server) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	now := time.Now()
	w := s.start(now)
	err := s.Conn.Send(Message{Type: "hello", Hello: &Hello{
		App: product.Name, BundleID: product.BundleID(), Version: product.Version, Protocol: Protocol,
		ReadOnly: s.ReadOnly, StartedAt: now, SchedulerAlive: w.alive,
	}})
	if err != nil {
		return err
	}
	events := make(chan error, 1)
	go func() { events <- s.watch(ctx, w) }()
	requests := make(chan error, 1)
	go func() { requests <- s.answerAll(ctx) }()
	select {
	case err = <-requests:
	case err = <-events:
	case <-ctx.Done():
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func (s *Server) answerAll(ctx context.Context) error {
	for {
		var req Request
		if err := s.Conn.Receive(&req); err != nil {
			return err
		}
		res := s.answer(ctx, req)
		err := s.Conn.Send(Message{Type: "response", Response: &res})
		if errors.Is(err, ErrTooBig) {
			err = s.Conn.Send(Message{Type: "response", Response: &Response{ID: req.ID, ExitCode: 1, Error: err.Error()}})
		}
		if err != nil {
			return err
		}
	}
}

func (s *Server) answer(ctx context.Context, req Request) Response {
	res := Response{ID: req.ID, ExitCode: 1}
	if !slices.Contains(Commands(s.ReadOnly), req.Command) {
		res.Error = "serve doesn't run " + req.Command
		return res
	}
	var extra []string
	var file string
	if slices.Contains(fileCommands, req.Command) {
		dir, err := os.MkdirTemp("", product.Command+"-serve-")
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer func() { _ = os.RemoveAll(dir) }()
		file = filepath.Join(dir, "export.zip")
		extra = []string{"--out=" + file}
	}
	ran, err := s.Run(ctx, req.Command, req.Args, extra)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.ExitCode, res.Error = ran.ExitCode, ran.Stderr
	if res.Output, err = s.shown(req.Command, ran); err != nil {
		res.ExitCode, res.Error = 1, err.Error()
		return res
	}
	if file != "" && ran.ExitCode == 0 {
		if res.File, err = os.ReadFile(file); err != nil {
			res.ExitCode, res.Error = 1, err.Error()
		}
	}
	return res
}

func (s *Server) shown(command string, ran Ran) (json.RawMessage, error) {
	out := bytes.TrimSpace(ran.Stdout)
	if len(out) == 0 {
		return nil, nil
	}
	if !json.Valid(out) {
		return nil, errors.New(command + " didn't answer JSON")
	}
	switch {
	case ran.ExitCode != 0:
	case command == "status":
		return reshape(out, func(st *runstatus.Status) any { return st.Own(time.Now()) })
	case command == "runs show" && s.ReadOnly:
		return reshape(out, func(e *history.Entry) any { return withoutDetail(e) })
	}
	return out, nil
}

func reshape[T any](raw []byte, f func(*T) any) (json.RawMessage, error) {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return json.Marshal(f(&v))
}

func withoutDetail(e *history.Entry) *history.Entry {
	e.Folder, e.SessionID = "", ""
	if r := e.Result; r != nil {
		r.Calls, r.Writes, r.PromptSource = nil, []agent.Write{}, ""
	}
	if p := e.Program; p != nil {
		p.Output, p.OutputTruncated = "", false
	}
	return e
}

func (s *Server) watch(ctx context.Context, w *watched) error {
	poll, ping := time.NewTicker(s.Poll), time.NewTicker(s.Ping)
	defer poll.Stop()
	defer ping.Stop()
	for {
		var msgs []Message
		select {
		case <-ctx.Done():
			return nil
		case <-ping.C:
			msgs = []Message{{Type: "ping"}}
		case now := <-poll.C:
			msgs = s.changes(w, now)
		}
		for _, m := range msgs {
			if err := s.Conn.Send(m); err != nil {
				return err
			}
		}
	}
}

func (s *Server) start(now time.Time) *watched {
	w := &watched{seen: map[string]bool{}}
	s.lookStatus(w, now)
	s.newNotifications(w)
	return w
}

func (s *Server) changes(w *watched, now time.Time) []Message {
	wasAlive, wasStatus := w.alive, w.status
	own := s.lookStatus(w, now)
	var msgs []Message
	if w.alive != wasAlive {
		msgs = append(msgs, Message{Type: "scheduler", SchedulerAlive: &w.alive})
	}
	if own != nil && !bytes.Equal(w.status, wasStatus) {
		msgs = append(msgs, Message{Type: "status", Status: own})
	}
	return append(msgs, s.newNotifications(w)...)
}

func (s *Server) lookStatus(w *watched, now time.Time) *runstatus.Status {
	st, err := runstatus.Load(s.RunStatus)
	if err != nil {
		return nil
	}
	w.alive = st.SchedulerAlive(now)
	own := st.Own(now)
	quiet := *own
	quiet.UpdatedAt, quiet.ValidUntil = time.Time{}, nil
	w.status, _ = json.Marshal(quiet)
	return own
}

func (s *Server) newNotifications(w *watched) []Message {
	f, err := notifications.Load(s.Notifications)
	if err != nil {
		return nil
	}
	var msgs []Message
	for i := range f.Notifications {
		n := &f.Notifications[i]
		if !w.seen[n.ID] {
			w.seen[n.ID] = true
			msgs = append(msgs, Message{Type: "notification", Notification: n})
		}
	}
	return msgs
}
