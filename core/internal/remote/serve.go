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

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

var fullCommands = []string{
	"status",
	"routines list", "routines show", "routines pause", "routines resume", "routines logs", "routines catch-up", "routines backfill", "routines dismiss",
	"hooks list", "hooks show", "hooks pause", "hooks resume", "hooks fire", "hooks logs", "hooks catch-up", "hooks dismiss",
	"watchers list", "watchers show",
	"runs", "runs show",
	"notifications list", "notifications ack", "notifications open",
	"run", "start", "stop", "doctor",
}

var readOnlyCommands = []string{
	"status",
	"routines list", "routines show",
	"hooks list", "hooks show",
	"watchers list", "watchers show",
	"runs", "runs show",
}

// FileCommands answer with a file (a zip of the logs) besides their output.
var FileCommands = []string{"routines logs", "hooks logs"}

// WindowCommand answers with the core's notifications.Window; serve answers it itself, and not read-only.
const WindowCommand = "notifications window"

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
	In            io.Reader
	Out           io.Writer
	RunStatus     string
	Notifications string
	ReadOnly      bool
	Executable    string
	OS            string
	Poll, Ping    time.Duration
	Run           func(ctx context.Context, command string, args map[string]any, extra []string) (Ran, error)
	conn          *Conn
}

type watched struct {
	status []byte
	alive  bool
	window []byte
}

// Serve says hello, then answers requests and sends events until the client goes away.
func (s *Server) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.conn = newConn(s.In, s.Out, maxRequest)
	now := time.Now()
	w := s.start(now)
	err := s.conn.Send(Message{Type: "hello", Hello: &Hello{
		App: product.Name, BundleID: product.BundleID(), Version: product.Version, Executable: s.Executable, OS: s.OS, Protocol: Protocol,
		ReadOnly: s.ReadOnly, StartedAt: now, SchedulerAlive: w.alive,
	}})
	if err != nil {
		return err
	}
	requests := make(chan Request)
	ended := make(chan error, 3)
	go func() { ended <- s.read(ctx, requests) }()
	go func() { ended <- s.answerAll(ctx, requests) }()
	go func() { ended <- s.watch(ctx, w) }()
	select {
	case err = <-ended:
	case <-ctx.Done():
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func (s *Server) read(ctx context.Context, requests chan<- Request) error {
	for {
		var req Request
		err := s.conn.Receive(&req)
		if errors.Is(err, errMalformed) {
			if err := s.respond(Response{ExitCode: 1, Error: err.Error()}); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		select {
		case requests <- req:
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *Server) answerAll(ctx context.Context, requests <-chan Request) error {
	for {
		select {
		case req := <-requests:
			if err := s.respond(s.answer(ctx, req)); err != nil {
				return err
			}
		case <-ctx.Done():
			return nil
		}
	}
}

func (s *Server) respond(res Response) error {
	err := s.conn.Send(Message{Type: "response", Response: &res})
	if errors.Is(err, ErrTooBig) {
		err = s.conn.Send(Message{Type: "response", Response: &Response{ID: res.ID, ExitCode: 1, Error: err.Error()}})
	}
	return err
}

func (s *Server) answer(ctx context.Context, req Request) Response {
	res := Response{ID: req.ID, ExitCode: 1}
	if req.Command == WindowCommand && !s.ReadOnly {
		out, err := s.window()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.ExitCode, res.Output = 0, out
		return res
	}
	if !slices.Contains(Commands(s.ReadOnly), req.Command) {
		res.Error = "serve doesn't run " + req.Command
		return res
	}
	var extra []string
	if req.Command == "hooks fire" && req.Args["dry_run"] != true {
		extra = append(extra, "--detach")
	}
	var file string
	if slices.Contains(FileCommands, req.Command) {
		dir, err := os.MkdirTemp("", product.Command+"-serve-")
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer func() { _ = os.RemoveAll(dir) }()
		file = filepath.Join(dir, "export.zip")
		extra = append(extra, "--out="+file)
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
	switch {
	case len(out) == 0, ran.ExitCode != 0 && s.ReadOnly:
		return nil, nil
	case !json.Valid(out):
		return nil, errors.New(command + " didn't answer JSON")
	case ran.ExitCode != 0:
		return out, nil
	case command == "status":
		return reshape(out, func(st *runstatus.Status) any { return s.status(st, time.Now()) })
	case command == "runs show" && s.ReadOnly:
		return reshape(out, func(e *history.Entry) any { return e.Public() })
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

func (s *Server) status(st *runstatus.Status, now time.Time) *runstatus.Status {
	own := st.Own(now)
	if s.ReadOnly {
		own.Waiting = nil
		for i := range own.Reasons {
			if own.Reasons[i].Acknowledge {
				own.Reasons[i].Detail = ""
			}
		}
	}
	return own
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
			if err := s.conn.Send(m); err != nil {
				return err
			}
		}
	}
}

func (s *Server) start(now time.Time) *watched {
	w := &watched{}
	s.lookStatus(w, now)
	if !s.ReadOnly {
		w.window, _ = s.window()
	}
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
	if s.ReadOnly {
		return msgs
	}
	if b, _ := s.window(); !bytes.Equal(b, w.window) {
		w.window = b
		msgs = append(msgs, Message{Type: "notification"})
	}
	return msgs
}

func (s *Server) lookStatus(w *watched, now time.Time) *runstatus.Status {
	st, err := runstatus.Load(s.RunStatus)
	if err != nil {
		return nil
	}
	w.alive = st.SchedulerAlive(now)
	own := s.status(st, now)
	quiet := *own
	quiet.UpdatedAt, quiet.ValidUntil = time.Time{}, nil
	w.status, _ = json.Marshal(quiet)
	return own
}

func (s *Server) window() ([]byte, error) {
	f, err := notifications.Load(s.Notifications)
	if err != nil {
		return nil, err
	}
	f.Notifications = slices.DeleteFunc(f.Notifications, notifications.IsSetup)
	return json.Marshal(f.Window())
}
