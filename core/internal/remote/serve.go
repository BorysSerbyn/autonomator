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
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type Ran struct {
	Stdout   []byte
	Stderr   string
	ExitCode int
}

type Server struct {
	In            io.Reader
	Out           io.Writer
	RunStatus     string
	Notifications string
	ReadOnly      bool
	ReadOnlyKey   bool
	Commands      []string
	FileCommands  []string
	Executable    string
	OS            string
	Poll, Ping    time.Duration
	Run           func(ctx context.Context, command string, args map[string]any, extra []string) (Ran, error)
	Worded        func(*runstatus.Status) *runstatus.Status
	conn          *serve.Conn
}

type watched struct {
	status []byte
	alive  bool
	notes  map[string][]byte
}

func (s *Server) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.conn = serve.NewConn(s.In, s.Out, serve.MaxRequest)
	now := time.Now()
	w := s.start(now)
	err := s.conn.Send(Message{Type: "hello", Hello: &serve.Hello{
		App: product.Name, BundleID: product.BundleID(), Version: product.Version, Executable: s.Executable, OS: s.OS, Protocol: serve.Protocol,
		Revision: serve.Revision, ReadOnly: s.ReadOnly, ReadOnlyKey: s.ReadOnlyKey, StartedAt: now, SchedulerAlive: w.alive,
	}})
	if err != nil {
		return err
	}
	for _, m := range s.notes(w, true) {
		if err := s.conn.Send(m); err != nil {
			return err
		}
	}
	requests := make(chan serve.Request)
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

func (s *Server) read(ctx context.Context, requests chan<- serve.Request) error {
	for {
		var req serve.Request
		err := s.conn.Receive(&req)
		if errors.Is(err, serve.ErrMalformed) {
			if err := s.respond(serve.Response{ExitCode: 1, Error: err.Error()}); err != nil {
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

func (s *Server) answerAll(ctx context.Context, requests <-chan serve.Request) error {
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

func (s *Server) respond(res serve.Response) error {
	err := s.conn.Send(Message{Type: "response", Response: &res})
	if errors.Is(err, serve.ErrTooBig) {
		err = s.conn.Send(Message{Type: "response", Response: &serve.Response{ID: res.ID, ExitCode: 1, Error: err.Error()}})
	}
	return err
}

func (s *Server) answer(ctx context.Context, req serve.Request) serve.Response {
	res := serve.Response{ID: req.ID, ExitCode: 1}
	if req.Command == serve.WindowCommand {
		out, err := s.window()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.ExitCode, res.Output = 0, out
		return res
	}
	if !slices.Contains(s.Commands, req.Command) {
		res.Error = "serve doesn't run " + req.Command
		return res
	}
	var extra []string
	var file string
	if slices.Contains(s.FileCommands, req.Command) {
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
	if s.Worded != nil {
		own = s.Worded(own)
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
	w := &watched{notes: map[string][]byte{}}
	s.lookStatus(w, now)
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
	return append(msgs, s.notes(w, false)...)
}

func (s *Server) notes(w *watched, replayed bool) []Message {
	f, err := notifications.Load(s.Notifications)
	if err != nil {
		return nil
	}
	var msgs []Message
	sent := map[string][]byte{}
	for _, n := range f.Notifications {
		b, err := json.Marshal(n)
		if err != nil {
			continue
		}
		sent[n.ID] = b
		if !bytes.Equal(w.notes[n.ID], b) {
			msgs = append(msgs, Message{Type: "notification", Notification: &n, Replayed: replayed})
		}
	}
	w.notes = sent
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
	return json.Marshal(f.Window())
}
