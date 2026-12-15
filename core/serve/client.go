package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

var ErrUnreachable = errors.New("can't be reached")

type IncompatibleError struct {
	Theirs *Hello
	Reason string
}

func (e *IncompatibleError) Error() string { return e.Reason }

type Transport interface {
	Dial() (io.ReadWriteCloser, error)
}

type Command struct {
	Path string
	Args []string
	Env  []string
	Hint func(lastLine string) string
}

func SSH(ssh, destination, command string, readOnly bool) Command {
	args := []string{"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ServerAliveInterval=15",
		"-o", "ConnectTimeout=10", "--", destination, ShellWord(command), "serve"}
	if readOnly {
		args = append(args, "--read-only")
	}
	hint := "run `ssh " + destination + "` yourself to see why"
	return Command{Path: ssh, Args: args, Hint: func(string) string { return hint }}
}

func (c Command) AsksReadOnly() bool { return slices.Contains(c.Args, "--read-only") }

func (c Command) Dial() (io.ReadWriteCloser, error) {
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Env = append(os.Environ(), c.Env...)
	ownGroup(cmd)
	p := &process{cmd: cmd, hint: c.Hint}
	cmd.Stderr = &p.stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, p.explained(err)
	}
	p.Reader, p.WriteCloser = out, in
	return p, nil
}

type process struct {
	io.Reader
	io.WriteCloser
	cmd    *exec.Cmd
	hint   func(string) string
	stderr tail
	once   sync.Once
	err    error
}

func (p *process) Close() error {
	p.once.Do(func() {
		_ = p.WriteCloser.Close()
		done := make(chan error, 1)
		go func() { done <- p.cmd.Wait() }()
		select {
		case p.err = <-done:
		case <-time.After(3 * time.Second):
			killGroup(p.cmd)
			p.err = <-done
		}
		if p.err != nil {
			p.err = p.explained(p.err)
		}
	})
	return p.err
}

func (p *process) explained(err error) error {
	last := p.stderr.lastLine()
	if last != "" {
		err = fmt.Errorf("%w: %s", err, last)
	}
	if p.hint != nil {
		if hint := p.hint(last); hint != "" {
			err = fmt.Errorf("%w; %s", err, hint)
		}
	}
	return err
}

type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	return len(b), nil
}

func (t *tail) lastLine() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(string(bytes.TrimSpace(t.buf)), "\n")
	return Printable(strings.TrimSpace(lines[len(lines)-1]))
}

func printableHello(h Hello) Hello {
	h.App, h.BundleID, h.Version, h.Executable, h.OS = Printable(h.App), Printable(h.BundleID), Printable(h.Version), Printable(h.Executable), Printable(h.OS)
	return h
}

var helloTimeout = 20 * time.Second

type Client[S, N any] struct {
	Hello   Hello
	conn    *Conn
	stream  io.ReadWriteCloser
	events  chan Message[S, N]
	more    chan struct{}
	closing chan struct{}
	done    chan struct{}
	mu      sync.Mutex
	queue   []Message[S, N]
	ended   bool
	nextID  int
	pending map[int]chan Response
	err     error
	once    sync.Once
	window  *window
	held    []Message[S, N]
	settled bool
}

func Dial[S, N any](ctx context.Context, t Transport, accept func(Hello) error) (*Client[S, N], error) {
	stream, err := t.Dial()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	c := &Client[S, N]{conn: NewConn(stream, stream, MaxMessage), stream: stream, events: make(chan Message[S, N]), more: make(chan struct{}, 1),
		closing: make(chan struct{}), done: make(chan struct{}), pending: map[int]chan Response{}}
	waiting, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	stop := context.AfterFunc(waiting, func() { _ = stream.Close() })
	var hello Message[S, N]
	err = c.conn.Receive(&hello)
	stop()
	if err == nil && (hello.Type != "hello" || hello.Hello == nil) {
		err = errors.New("its first message wasn't hello")
	}
	if err != nil {
		closed := stream.Close()
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case waiting.Err() != nil:
			err = fmt.Errorf("no answer within %s", helloTimeout)
		case closed != nil:
			err = closed
		}
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	c.Hello = adapted(printableHello(*hello.Hello), asksReadOnly(t))
	var refused error
	if accept != nil {
		refused = accept(c.Hello)
	}
	if c.Hello.Protocol != Protocol {
		refused = &IncompatibleError{Theirs: &c.Hello, Reason: fmt.Sprintf("it runs %s %s, on serve protocol %d; this speaks protocol %d",
			c.Hello.App, c.Hello.Version, c.Hello.Protocol, Protocol)}
	}
	if refused != nil {
		_ = stream.Close()
		return nil, refused
	}
	if c.Hello.Revision == 0 {
		c.window = &window{ask: make(chan struct{}, 1), failing: true, sent: map[string]json.RawMessage{}}
		c.window.want()
		go c.followWindow()
	}
	go c.read()
	go c.pump()
	return c, nil
}

func (c *Client[S, N]) read() {
	var err error
	for {
		var m Message[S, N]
		if err = c.conn.Receive(&m); err != nil {
			break
		}
		if m.Type != "response" || m.Response == nil {
			if c.window == nil || !c.window.heard(m.Type == "notification" && m.Notification == nil) {
				c.enqueueOrHold(m)
			}
			continue
		}
		c.mu.Lock()
		waiting := c.pending[m.Response.ID]
		delete(c.pending, m.Response.ID)
		c.mu.Unlock()
		if waiting != nil {
			waiting <- *m.Response
		}
	}
	if closed := c.stream.Close(); closed != nil {
		err = closed
	}
	c.mu.Lock()
	c.err, c.ended = fmt.Errorf("%w: %w", ErrUnreachable, err), true
	c.mu.Unlock()
	close(c.done)
	c.signal()
}

func (c *Client[S, N]) enqueueOrHold(m Message[S, N]) {
	c.mu.Lock()
	if c.window != nil && !c.settled {
		c.held = append(c.held, m)
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	c.enqueue(m)
}

func (c *Client[S, N]) settle(first []Message[S, N]) {
	c.mu.Lock()
	c.queue = append(append(c.queue, first...), c.held...)
	c.held, c.settled = nil, true
	c.mu.Unlock()
	c.signal()
}

func (c *Client[S, N]) enqueue(ms ...Message[S, N]) {
	c.mu.Lock()
	c.queue = append(c.queue, ms...)
	c.mu.Unlock()
	c.signal()
}

func (c *Client[S, N]) signal() {
	select {
	case c.more <- struct{}{}:
	default:
	}
}

func (c *Client[S, N]) pump() {
	defer close(c.events)
	for {
		c.mu.Lock()
		queued, ended := c.queue, c.ended
		c.queue = nil
		c.mu.Unlock()
		for _, m := range queued {
			select {
			case c.events <- m:
			case <-c.closing:
				return
			}
		}
		if ended && len(queued) == 0 {
			return
		}
		if len(queued) == 0 {
			<-c.more
		}
	}
}

func (c *Client[S, N]) Do(ctx context.Context, command string, args map[string]any) (Response, error) {
	answer := make(chan Response, 1)
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.pending[id] = answer
	c.mu.Unlock()
	forget := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}
	if err := c.conn.Send(Request{ID: id, Command: command, Args: args}); err != nil {
		forget()
		return Response{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	select {
	case res := <-answer:
		return res, nil
	case <-c.done:
		return Response{}, c.Err()
	case <-ctx.Done():
		forget()
		return Response{}, ctx.Err()
	}
}

func (c *Client[S, N]) Events() <-chan Message[S, N] { return c.events }

func (c *Client[S, N]) Done() <-chan struct{} { return c.done }

func (c *Client[S, N]) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *Client[S, N]) Close() error {
	c.once.Do(func() { close(c.closing) })
	return c.stream.Close()
}
