package fakeserve

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

type Serve struct {
	Hello       wire.Hello
	Answers     map[string]json.RawMessage
	Failures    map[string]string
	Window      wire.Window
	Unreachable error
	Plain       bool
	mu          sync.Mutex
	conns       map[*wire.Conn]io.Closer
	asked       []wire.Request
	dials       int
}

func New() *Serve {
	var hello, status wire.Message
	must(json.Unmarshal(Example("hello.message.json"), &hello))
	must(json.Unmarshal(Example("status.message.json"), &status))
	statusOutput, err := json.Marshal(status.Status)
	must(err)
	return &Serve{
		Hello: *hello.Hello,
		Answers: map[string]json.RawMessage{
			"status":           statusOutput,
			"automations list": Example("automations-list.json"),
			"runs":             Example("runs.json"),
			"runs show":        Example("runs-show.json"),
		},
		Failures: map[string]string{},
		Window:   wire.Window{Notifications: []wire.Notification{}},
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
	unreachable, hello, plain := s.Unreachable, s.Hello, s.Plain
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
	conn := wire.NewConn(toServe, toRelay)
	s.mu.Lock()
	if s.conns == nil {
		s.conns = map[*wire.Conn]io.Closer{}
	}
	s.conns[conn] = toRelay
	s.mu.Unlock()
	go func() {
		defer func() {
			_ = toRelay.Close()
			s.mu.Lock()
			delete(s.conns, conn)
			s.mu.Unlock()
		}()
		if conn.Send(wire.Message{Type: "hello", Hello: &hello}) != nil {
			return
		}
		for {
			var req wire.Request
			if conn.Receive(&req) != nil {
				return
			}
			s.mu.Lock()
			s.asked = append(s.asked, req)
			res := wire.Response{ID: req.ID, Output: s.Answers[req.Command]}
			if req.Command == wire.WindowCommand {
				res.Output, _ = json.Marshal(s.Window)
			}
			if why, failed := s.Failures[req.Command]; failed {
				res = wire.Response{ID: req.ID, ExitCode: 1, Error: "Error: " + why}
			}
			s.mu.Unlock()
			if conn.Send(wire.Message{Type: "response", Response: &res}) != nil {
				return
			}
		}
	}()
	return pipes{Reader: fromServe, WriteCloser: fromRelay, closers: []io.Closer{fromServe, toServe}}, nil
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
	s.Window.Notifications = append(s.Window.Notifications, list...)
	s.Window.Count = len(s.Window.Notifications)
	s.mu.Unlock()
	s.Send(wire.Message{Type: "notification"})
}

func (s *Serve) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, end := range s.conns {
		_ = end.Close()
	}
}

func (s *Serve) Asked() []wire.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]wire.Request(nil), s.asked...)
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
