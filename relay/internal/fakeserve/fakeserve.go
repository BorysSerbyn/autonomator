// Package fakeserve is a core's serve for tests, over pipes: never ssh.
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

// Serve answers the relay as a core's serve --read-only would.
type Serve struct {
	Hello wire.Hello
	// Answers are each command's output, by command; Failures are its error.
	Answers  map[string]json.RawMessage
	Failures map[string]string
	// Unreachable fails each dial with it.
	Unreachable error
	// Plain is a core whose key for the relay isn't restricted: ssh runs
	// what the relay asks for, which serves nothing.
	Plain bool
	mu    sync.Mutex
	conns map[*wire.Conn]io.Closer
	asked []wire.Request
	dials int
}

// New is a read-only core on the relay's protocol, answering with the
// contracts' examples (contracts/examples/serve).
func New() *Serve {
	var hello, status wire.Message
	must(json.Unmarshal(Example("hello.message.json"), &hello))
	must(json.Unmarshal(Example("status.message.json"), &status))
	statusOutput, err := json.Marshal(status.Status)
	must(err)
	return &Serve{
		Hello: *hello.Hello,
		Answers: map[string]json.RawMessage{
			"status":        statusOutput,
			"routines list": Example("routines-list.json"),
			"hooks list":    Example("hooks-list.json"),
			"runs":          Example("runs.json"),
			"runs show":     Example("runs-show.json"),
		},
		Failures: map[string]string{},
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Example is a file of contracts/examples/serve.
func Example(name string) json.RawMessage {
	_, here, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(here), "..", "..", "..", "contracts", "examples", "serve", name))
	must(err)
	return b
}

// Dial opens a session with it.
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

// Send sends a message unasked on every open session.
func (s *Serve) Send(m wire.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.Send(m)
	}
}

// Drop ends every open session from its end.
func (s *Serve) Drop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, end := range s.conns {
		_ = end.Close()
	}
}

// Asked are the requests it was sent.
func (s *Serve) Asked() []wire.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]wire.Request(nil), s.asked...)
}

// Dials is how many sessions were opened.
func (s *Serve) Dials() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dials
}

// Set changes it under its lock.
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
