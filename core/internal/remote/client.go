package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/BorysSerbyn/autonomator/core/internal/procgroup"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// ErrUnreachable is a session that couldn't be had, or ended.
var ErrUnreachable = errors.New("can't be reached")

// IncompatibleError is a remote running another app or protocol, or on an OS that can't be a remote.
type IncompatibleError struct {
	Theirs, Ours Hello
	Reason       string
}

func (e *IncompatibleError) Error() string {
	if e.Reason != "" {
		return e.Reason
	}
	return fmt.Sprintf("it runs %s %s (protocol %d), this is %s %s (protocol %d)",
		e.Theirs.App, e.Theirs.Version, e.Theirs.Protocol, e.Ours.App, e.Ours.Version, e.Ours.Protocol)
}

// Transport opens a byte stream to a remote's serve.
type Transport interface {
	Dial() (io.ReadWriteCloser, error)
}

// Command is a transport that runs a command whose stdio is serve's.
type Command struct {
	Path string
	Args []string
	Env  []string
	Hint string
}

// SSHTransport is the system's ssh to a destination, sharing one connection
// per destination where it can (in controlDir).
type SSHTransport struct {
	Command
	reset []string
}

// SSH is the transport through the system's ssh to a destination, whose
// command (autono, or its path) runs serve.
func SSH(ssh, destination, command string, readOnly bool, controlDir string) SSHTransport {
	control := controlOptions(controlDir)
	opts := append([]string{"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ServerAliveInterval=15",
		"-o", "ConnectTimeout=10"}, control...)
	args := append(slices.Clone(opts), "--", destination, ShellWord(command), "serve")
	if readOnly {
		args = append(args, "--read-only")
	}
	t := SSHTransport{Command: Command{Path: ssh, Args: args, Hint: "run `ssh " + destination + "` yourself to see why"}}
	if len(control) > 0 {
		t.reset = append(append([]string{"-O", "exit"}, control...), "--", destination)
	}
	return t
}

// Reset ends the shared connection, which may be dead after a sleep.
func (t SSHTransport) Reset() {
	if len(t.reset) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.Path, t.reset...)
	cmd.Env = append(os.Environ(), t.Env...)
	noWindow(cmd)
	_ = cmd.Run()
}

// ShellWord is s as one word for a POSIX shell.
func ShellWord(s string) string {
	if rest, ok := strings.CutPrefix(s, "~/"); ok {
		return "~/" + ShellWord(rest)
	}
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Dial starts the command.
func (c Command) Dial() (io.ReadWriteCloser, error) {
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Env = append(os.Environ(), c.Env...)
	procgroup.New(cmd)
	noWindow(cmd)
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
	hint   string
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
			procgroup.Signal(p.cmd, true)
			p.err = <-done
		}
		if p.err != nil {
			p.err = p.explained(p.err)
		}
	})
	return p.err
}

func (p *process) explained(err error) error {
	if last := p.stderr.lastLine(); last != "" {
		err = fmt.Errorf("%w: %s", err, last)
	}
	if p.hint != "" {
		err = fmt.Errorf("%w; %s", err, p.hint)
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

// Printable is s without control characters, for text a remote sent.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func printableHello(h Hello) Hello {
	h.App, h.BundleID, h.Version, h.Executable, h.OS = Printable(h.App), Printable(h.BundleID), Printable(h.Version), Printable(h.Executable), Printable(h.OS)
	return h
}

var helloTimeout = 20 * time.Second

// Client is a session with a remote's serve.
type Client struct {
	Hello   Hello
	conn    *Conn
	stream  io.ReadWriteCloser
	events  chan Message
	more    chan struct{}
	closing chan struct{}
	done    chan struct{}
	mu      sync.Mutex
	queue   []Message
	ended   bool
	nextID  int
	pending map[int]chan Response
	err     error
	once    sync.Once
}

// Dial opens a session: its hello must be this app's, on this protocol.
func Dial(ctx context.Context, t Transport) (*Client, error) {
	stream, err := t.Dial()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	c := &Client{conn: NewConn(stream, stream), stream: stream, events: make(chan Message), more: make(chan struct{}, 1),
		closing: make(chan struct{}), done: make(chan struct{}), pending: map[int]chan Response{}}
	waiting, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	stop := context.AfterFunc(waiting, func() { _ = stream.Close() })
	var hello Message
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
	c.Hello = printableHello(*hello.Hello)
	ours := Hello{App: product.Name, BundleID: product.BundleID(), Version: product.Version, Protocol: Protocol}
	switch {
	case c.Hello.BundleID != ours.BundleID || c.Hello.Protocol != ours.Protocol:
		_ = stream.Close()
		return nil, &IncompatibleError{Theirs: c.Hello, Ours: ours}
	case c.Hello.OS == "windows":
		_ = stream.Close()
		return nil, &IncompatibleError{Theirs: c.Hello, Ours: ours, Reason: "it runs on Windows, which can't be a remote yet"}
	}
	go c.read()
	go c.pump()
	return c, nil
}

func (c *Client) read() {
	var err error
	for {
		var m Message
		if err = c.conn.Receive(&m); err != nil {
			break
		}
		if m.Type != "response" || m.Response == nil {
			c.mu.Lock()
			c.queue = append(c.queue, m)
			c.mu.Unlock()
			c.signal()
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

func (c *Client) signal() {
	select {
	case c.more <- struct{}{}:
	default:
	}
}

func (c *Client) pump() {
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

// Do runs a command on the remote and returns its answer.
func (c *Client) Do(ctx context.Context, command string, args map[string]any) (Response, error) {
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

// Events are what the remote sends unasked, none dropped; closed once the session has ended and they're all read.
func (c *Client) Events() <-chan Message { return c.events }

// Done is closed when the session ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err is why the session ended.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the session; events not read yet are dropped.
func (c *Client) Close() error {
	c.once.Do(func() { close(c.closing) })
	return c.stream.Close()
}

// Once opens a session, runs one command and closes it.
func Once(ctx context.Context, t Transport, command string, args map[string]any) (Response, error) {
	res, err := Each(ctx, t, command, []map[string]any{args})
	if len(res) == 0 {
		return Response{}, err
	}
	return res[0], err
}

// Each opens a session, runs a command once for each set of args, in order, and closes it; it stops at the
// first answer that failed, returning the answers so far.
func Each(ctx context.Context, t Transport, command string, args []map[string]any) ([]Response, error) {
	c, err := Dial(ctx, t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	var out []Response
	for _, a := range args {
		res, err := c.Do(ctx, command, a)
		if err != nil {
			return out, err
		}
		out = append(out, res)
		if res.Err() != nil {
			break
		}
	}
	return out, nil
}
