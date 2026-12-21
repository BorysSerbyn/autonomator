package fakeserve

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type Serve struct {
	Hello       serve.Hello
	Status      wire.RunStatus
	Answers     map[string]json.RawMessage
	Rows        map[string]json.RawMessage
	Failures    map[string]string
	Refuse      func(serve.Request) string
	Notes       []wire.Notification
	Unreachable error
	Plain       bool
	mu          sync.Mutex
	conns       map[*serve.Conn]io.Closer
	asked       []serve.Request
	dials       int
}

func New() *Serve {
	var hello, status, rows wire.Message
	must(json.Unmarshal(Example("hello.message.json"), &hello))
	must(json.Unmarshal(Example("rows.message.json"), &rows))
	must(json.Unmarshal(Example("status.message.json"), &status))
	return &Serve{
		Hello:  *hello.Hello,
		Status: *status.Status,
		Rows:   rows.Rows,
		Answers: map[string]json.RawMessage{
			"status":    Example("status.json"),
			"runs":      Example("runs.json"),
			"runs show": Example("runs-show.json"),
		},
		Failures: map[string]string{},
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func Example(name string) json.RawMessage {
	_, here, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(here), "..", "..", "..", "contracts", "examples", "serve", name))
	must(err)
	return b
}

func (s *Serve) Dial() (io.ReadWriteCloser, error) {
	s.mu.Lock()
	s.dials++
	unreachable, hello, status, plain, notes := s.Unreachable, s.Hello, s.Status, s.Plain, s.Notes
	s.mu.Unlock()
	if unreachable != nil {
		return nil, unreachable
	}
	if plain {
		r, w := io.Pipe()
		_ = w.Close()
		return pipes{Reader: r, WriteCloser: w}, nil
	}
	toServe, fromRelay := io.Pipe()
	fromServe, toRelay := io.Pipe()
	conn := serve.NewConn(toServe, toRelay, serve.MaxRequest)
	go func() {
		defer func() {
			_ = toRelay.Close()
			s.mu.Lock()
			delete(s.conns, conn)
			s.mu.Unlock()
		}()
		if !s.greet(conn, toRelay, hello, status, notes) {
			return
		}
		for {
			var req serve.Request
			if conn.Receive(&req) != nil {
				return
			}
			s.mu.Lock()
			s.asked = append(s.asked, req)
			res := serve.Response{ID: req.ID, Output: s.Answers[req.Command]}
			why, failed := s.Failures[req.Command]
			if s.Refuse != nil {
				if refused := s.Refuse(req); refused != "" {
					why, failed = refused, true
				}
			}
			if failed {
				res = serve.Response{ID: req.ID, ExitCode: 1, Error: "Error: " + why}
			}
			s.mu.Unlock()
			if conn.Send(wire.Message{Type: "response", Response: &res}) != nil {
				return
			}
		}
	}()
	return pipes{Reader: fromServe, WriteCloser: fromRelay, closers: []io.Closer{fromServe, toServe}}, nil
}

func (s *Serve) greet(conn *serve.Conn, toRelay io.Closer, hello serve.Hello, status wire.RunStatus, notes []wire.Notification) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns == nil {
		s.conns = map[*serve.Conn]io.Closer{}
	}
	s.conns[conn] = toRelay
	for _, m := range []wire.Message{{Type: "hello", Hello: &hello}, {Type: "replay", Replay: notes},
		{Type: "rows", Rows: s.Rows}, {Type: "status", Status: &status}} {
		if conn.Send(m) != nil {
			return false
		}
	}
	return true
}

func (s *Serve) Send(m wire.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.Send(m)
	}
}

func (s *Serve) Notify(list ...wire.Notification) {
	s.mu.Lock()
	s.Notes = append(s.Notes, list...)
	s.mu.Unlock()
	for _, n := range list {
		s.Send(wire.Message{Type: "notification", Notification: &n})
	}
}

func (s *Serve) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, end := range s.conns {
		_ = end.Close()
	}
}

func (s *Serve) Asked() []serve.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]serve.Request(nil), s.asked...)
}

func (s *Serve) Dials() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dials
}

func (s *Serve) Set(change func(*Serve)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s)
}

type pipes struct {
	io.Reader
	io.WriteCloser
	closers []io.Closer
}

func (p pipes) Close() error {
	errs := []error{p.WriteCloser.Close()}
	for _, c := range p.closers {
		errs = append(errs, c.Close())
	}
	return errors.Join(errs...)
}
