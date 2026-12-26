package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	Status        func() *runstatus.Status
	Judgements    func() uint64
	Notifications func() (*notifications.File, error)
	ReadOnly      bool
	ReadOnlyKey   bool
	Commands      []string
	FileCommands  []string
	Executable    string
	OS            string
	Poll, Ping    time.Duration
	Run           func(ctx context.Context, command string, args map[string]any, extra []string) (Ran, error)
	Lists         []string
	conn          *serve.Conn
	started       os.FileInfo
	answering     *sync.Mutex
}

type watched struct {
	status []byte
	judged uint64
	rows   []byte
	sent   map[string][]byte
}

func (s *Server) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.started, _ = os.Stat(s.Executable)
	s.answering = &sync.Mutex{}
	s.conn = serve.NewConn(s.In, s.Out, serve.MaxRequest)
	w := &watched{judged: math.MaxUint64}
	err := s.conn.Send(Message{Type: "hello", Hello: &serve.Hello{
		App: product.Name, BundleID: product.BundleID(), Version: product.Version, Executable: s.Executable, OS: s.OS, Protocol: serve.Protocol,
		ReadOnlyKey: s.ReadOnlyKey, StartedAt: time.Now(),
	}})
	if err != nil {
		return err
	}
	requests := make(chan serve.Request)
	ended := make(chan error, 3)
	go func() { ended <- s.read(ctx, requests) }()
	go func() {
		if err := s.sendAll(s.changes(ctx, w)); err != nil {
			ended <- err
			return
		}
		go func() { ended <- s.answerAll(ctx, requests) }()
		ended <- s.watch(ctx, w)
	}()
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
			if err := Respond(s.conn, &serve.Response{ExitCode: 1, Error: err.Error()}); err != nil {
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
			s.answering.Lock()
			err := Respond(s.conn, s.answer(ctx, req))
			s.answering.Unlock()
			if err != nil {
				return err
			}
		case <-ctx.Done():
			return nil
		}
	}
}

func Respond(conn *serve.Conn, res *serve.Response) error {
	err := conn.Send(Message{Type: "response", Response: res})
	if errors.Is(err, serve.ErrTooBig) {
		err = conn.Send(Message{Type: "response", Response: &serve.Response{ID: res.ID, ExitCode: 1, Error: err.Error()}})
	}
	return err
}

func (s *Server) answer(ctx context.Context, req serve.Request) *serve.Response {
	res := &serve.Response{ID: req.ID, ExitCode: 1}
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
		case <-poll.C:
			if s.replaced() && s.answering.TryLock() {
				return nil
			}
			msgs = s.changes(ctx, w)
		}
		if err := s.sendAll(msgs); err != nil {
			return err
		}
	}
}

func (s *Server) replaced() bool {
	installed, err := os.Stat(s.Executable)
	return err == nil && !os.SameFile(s.started, installed)
}

func (s *Server) sendAll(msgs []Message) error {
	for _, m := range msgs {
		if err := s.conn.Send(m); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) changes(ctx context.Context, w *watched) []Message {
	var msgs []Message
	if f, err := s.Notifications(); err == nil {
		msgs = w.noteMessages(f)
	}
	if n := s.Judgements(); n != w.judged {
		w.judged = n
		rows := s.rows(ctx)
		if b, _ := json.Marshal(rows); !bytes.Equal(b, w.rows) {
			w.rows = b
			msgs = append(msgs, Message{Type: "rows", Rows: rows})
		}
	}
	st := s.Status()
	if st == nil {
		return msgs
	}
	quiet := *st
	quiet.UpdatedAt, quiet.ValidUntil = time.Time{}, nil
	was := w.status
	if w.status, _ = json.Marshal(quiet); bytes.Equal(w.status, was) {
		return msgs
	}
	return append(msgs, Message{Type: "status", Status: st})
}

func (s *Server) rows(ctx context.Context) map[string]json.RawMessage {
	rows := map[string]json.RawMessage{}
	for _, command := range s.Lists {
		list := json.RawMessage("[]")
		if ran, err := s.Run(ctx, command, nil, nil); err == nil && ran.ExitCode == 0 && json.Valid(ran.Stdout) {
			list = bytes.TrimSpace(ran.Stdout)
		}
		rows[strings.Fields(command)[0]] = list
	}
	return rows
}

func (w *watched) noteMessages(f *notifications.File) []Message {
	if w.sent == nil {
		w.sent = sentOf(f)
		return []Message{{Type: "replay", Replay: f.Notifications}}
	}
	var msgs []Message
	sent := sentOf(f)
	for _, n := range f.Notifications {
		if !bytes.Equal(w.sent[n.ID], sent[n.ID]) {
			msgs = append(msgs, Message{Type: "notification", Notification: &n})
		}
	}
	w.sent = sent
	return msgs
}

func sentOf(f *notifications.File) map[string][]byte {
	sent := map[string][]byte{}
	for _, n := range f.Notifications {
		b, err := json.Marshal(n)
		if err != nil {
			continue
		}
		sent[n.ID] = b
	}
	return sent
}
