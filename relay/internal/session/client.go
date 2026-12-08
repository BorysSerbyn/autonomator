// Package session is the relay's read-only session with a core's serve, and
// the link that keeps one open.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

// ErrUnreachable is a session that couldn't be had, or ended.
var ErrUnreachable = errors.New("can't be reached")

// IncompatibleError is a core on another protocol, or on an OS that can't be a remote.
type IncompatibleError struct {
	Hello  wire.Hello
	Reason string
}

func (e *IncompatibleError) Error() string { return e.Reason }

// NotReadOnlyError is a core whose key for the relay isn't restricted to
// serve --read-only: no serve answered (Hello is nil), or one that could do more.
type NotReadOnlyError struct {
	Hello *wire.Hello
}

func (e *NotReadOnlyError) Error() string {
	return "its key for the relay isn't restricted to `serve --read-only`: its authorized_keys line must force it"
}

var helloTimeout = 20 * time.Second

// Client is a session with a core's serve.
type Client struct {
	Hello   wire.Hello
	conn    *wire.Conn
	stream  io.ReadWriteCloser
	done    chan struct{}
	mu      sync.Mutex
	nextID  int
	pending map[int]chan wire.Response
	err     error
}

// Dial opens a session, refusing one that isn't read-only or speaks another
// protocol; onMessage gets what the core sends unasked.
func Dial(ctx context.Context, t Transport, onMessage func(wire.Message)) (*Client, error) {
	stream, err := t.Dial()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	c := &Client{conn: wire.NewConn(stream, stream), stream: stream, done: make(chan struct{}), pending: map[int]chan wire.Response{}}
	waiting, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	stop := context.AfterFunc(waiting, func() { _ = stream.Close() })
	var hello wire.Message
	err = c.conn.Receive(&hello)
	stop()
	if err == nil && (hello.Type != "hello" || hello.Hello == nil) {
		err = errors.New("its first message wasn't hello")
	}
	if err != nil {
		closed := stream.Close()
		switch {
		case errors.Is(err, io.EOF) && closed == nil && ctx.Err() == nil:
			// The command the relay asks for does nothing: only a forced command serves.
			return nil, &NotReadOnlyError{}
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case waiting.Err() != nil:
			err = fmt.Errorf("no answer within %s", helloTimeout)
		case closed != nil:
			err = closed
		}
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	h := *hello.Hello
	h.App, h.Version, h.OS = wire.Printable(h.App), wire.Printable(h.Version), wire.Printable(h.OS)
	if err := check(h); err != nil {
		_ = stream.Close()
		return nil, err
	}
	c.Hello = h
	go c.read(onMessage)
	return c, nil
}

func check(h wire.Hello) error {
	switch {
	case h.Protocol != wire.Protocol:
		return &IncompatibleError{Hello: h, Reason: fmt.Sprintf("it runs %s %s, on serve protocol %d; the relay speaks %d", h.App, h.Version, h.Protocol, wire.Protocol)}
	case h.OS == "windows":
		return &IncompatibleError{Hello: h, Reason: "it runs on Windows, which can't be a remote"}
	case !h.ReadOnly:
		return &NotReadOnlyError{Hello: &h}
	}
	return nil
}

func (c *Client) read(onMessage func(wire.Message)) {
	var err error
	for {
		var m wire.Message
		if err = c.conn.Receive(&m); err != nil {
			break
		}
		if m.Type != "response" || m.Response == nil {
			if onMessage != nil {
				onMessage(m)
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
	c.err = fmt.Errorf("%w: %w", ErrUnreachable, err)
	c.mu.Unlock()
	close(c.done)
}

// Do runs a read-only command on the core and decodes its output into out.
func (c *Client) Do(ctx context.Context, command string, args map[string]any, out any) error {
	answer := make(chan wire.Response, 1)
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
	if err := c.conn.Send(wire.Request{ID: id, Command: command, Args: args}); err != nil {
		forget()
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	select {
	case res := <-answer:
		if err := res.Err(); err != nil {
			return err
		}
		return json.Unmarshal(res.Output, out)
	case <-c.done:
		return c.Err()
	case <-ctx.Done():
		forget()
		return ctx.Err()
	}
}

// Done is closed when the session ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err is why the session ended.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the session.
func (c *Client) Close() error { return c.stream.Close() }
