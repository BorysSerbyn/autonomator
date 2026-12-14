package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type status struct {
	Health string `json:"health"`
}

type note struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type message = Message[status, note]

const app, bundleID = "Acme", "dev.acme"

func acmeOnly(h Hello) error {
	if h.BundleID != bundleID {
		return &IncompatibleError{Theirs: &h, Reason: "it runs " + h.App + " " + h.Version + ", another app"}
	}
	return nil
}

func fakeServe(in io.Reader, out io.Writer, ping time.Duration) {
	conn := NewConn(in, out, MaxRequest)
	_ = conn.Send(message{Type: "hello", Hello: &Hello{App: app, BundleID: bundleID, Protocol: Protocol, Revision: Revision, ReadOnly: true}})
	if ping > 0 {
		go func() {
			for range time.Tick(ping) {
				if conn.Send(message{Type: "ping"}) != nil {
					return
				}
			}
		}()
	}
	for {
		var req Request
		if conn.Receive(&req) != nil {
			return
		}
		b, _ := json.Marshal(map[string]any{"command": req.Command, "args": req.Args})
		_ = conn.Send(message{Type: "response", Response: &Response{ID: req.ID, Output: b}})
	}
}

const fakeSSHEnv, fakeSSHArgs = "REMOTE_TEST_FAKE_SSH", "REMOTE_TEST_FAKE_SSH_ARGS"

func TestMain(m *testing.M) {
	switch os.Getenv(fakeSSHEnv) {
	case "serve":
		b, _ := json.Marshal(os.Args[1:])
		_ = os.WriteFile(os.Getenv(fakeSSHArgs), b, 0o600)
		fakeServe(os.Stdin, os.Stdout, 0)
		os.Exit(0)
	case "fail":
		fmt.Fprintln(os.Stderr, "Host key verification failed.")
		os.Exit(255)
	}
	os.Exit(m.Run())
}

type stream struct {
	io.Reader
	toServer *io.PipeWriter
	end      func()
}

func (s *stream) Write(b []byte) (int, error) { return s.toServer.Write(b) }

func (s *stream) Close() error {
	_ = s.toServer.Close()
	s.end()
	return nil
}

type fakeTransport struct {
	t        *testing.T
	mu       sync.Mutex
	dials    int
	fail     func(dial int) bool
	hello    *Hello
	mute     bool
	drop     bool
	sessions []func()
}

func (f *fakeTransport) Dial() (io.ReadWriteCloser, error) {
	f.mu.Lock()
	f.dials++
	n, fail := f.dials, f.fail
	f.mu.Unlock()
	if fail != nil && fail(n) {
		return nil, errors.New("connection refused")
	}
	fromServer, toClient := io.Pipe()
	fromClient, toServer := io.Pipe()
	end := func() { _ = toClient.Close(); _ = fromClient.Close() }
	f.mu.Lock()
	f.sessions = append(f.sessions, end)
	f.mu.Unlock()
	if f.hello != nil || f.mute || f.drop {
		hello := f.hello
		if f.drop {
			hello = &Hello{App: app, BundleID: bundleID, Protocol: Protocol, Revision: Revision}
		}
		go func() {
			if hello != nil {
				b, _ := json.Marshal(message{Type: "hello", Hello: hello})
				_, _ = toClient.Write(append(b, '\n'))
			}
			if f.drop {
				end()
			}
			_, _ = io.Copy(io.Discard, fromClient)
		}()
		return &stream{Reader: fromServer, toServer: toServer, end: end}, nil
	}
	go func() {
		fakeServe(fromClient, toClient, 0)
		end()
	}()
	return &stream{Reader: fromServer, toServer: toServer, end: end}, nil
}

func dial(t *testing.T, tr Transport, accept func(Hello) error) (*Client[status, note], error) {
	t.Helper()
	c, err := Dial[status, note](context.Background(), tr, accept)
	if err == nil {
		t.Cleanup(func() { _ = c.Close() })
	}
	return c, err
}

func TestClient(t *testing.T) {
	ctx := context.Background()
	c, err := dial(t, &fakeTransport{t: t}, acmeOnly)
	if err != nil {
		t.Fatal(err)
	}
	if c.Hello.BundleID != bundleID || c.Hello.Protocol != Protocol {
		t.Fatalf("%+v", c.Hello)
	}
	var wg sync.WaitGroup
	for _, routine := range []string{"a", "b", "c"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := c.Do(ctx, "automations show", map[string]any{"routine": routine})
			if err != nil || !strings.Contains(string(res.Output), `"routine":"`+routine+`"`) {
				t.Errorf("%s: %v %s", routine, err, res.Output)
			}
		}()
	}
	wg.Wait()
	_ = c.Close()
	<-c.Done()
	if _, err := c.Do(ctx, "status", nil); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("after closing: %v", err)
	}
	if _, err := dial(t, &fakeTransport{t: t, fail: func(int) bool { return true }}, nil); !errors.Is(err, ErrUnreachable) {
		t.Errorf("refused: %v", err)
	}
	other := Hello{App: "Other", BundleID: "com.example.other", Version: "9.0.0", Protocol: Protocol}
	var incompatible *IncompatibleError
	if _, err := dial(t, &fakeTransport{t: t, hello: &other}, acmeOnly); !errors.As(err, &incompatible) || !strings.Contains(err.Error(), "Other 9.0.0") {
		t.Errorf("another app, refused: %v", err)
	}
	if c, err := dial(t, &fakeTransport{t: t, hello: &other}, nil); err != nil || c.Hello.App != "Other" {
		t.Errorf("another app, accepted: %v", err)
	}
	newer := Hello{App: app, BundleID: bundleID, Version: "99.0.0", Protocol: Protocol + 1}
	if _, err := dial(t, &fakeTransport{t: t, hello: &newer}, nil); !errors.As(err, &incompatible) || incompatible.Theirs.Protocol != Protocol+1 {
		t.Errorf("another protocol: %v", err)
	}
}

func fakeSSH(t *testing.T, mode, command string) (Command, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(t.TempDir(), "args.json")
	ssh := SSH(exe, "me@homelab", command, true)
	ssh.Env = []string{fakeSSHEnv + "=" + mode, fakeSSHArgs + "=" + argsFile}
	return ssh, argsFile
}

func TestSSH(t *testing.T) {
	ssh, argsFile := fakeSSH(t, "serve", "/opt/my apps/autono")
	c, err := dial(t, ssh, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := c.Do(context.Background(), "automations list", nil); err != nil || !strings.Contains(string(res.Output), `"automations list"`) {
		t.Fatalf("%v %+v", err, res)
	}
	var args []string
	raw, err := os.ReadFile(argsFile)
	if err != nil || json.Unmarshal(raw, &args) != nil {
		t.Fatalf("%v %s", err, raw)
	}
	at := slices.Index(args, "--")
	if at < 0 || !slices.Equal(args[at:], []string{"--", "me@homelab", "'/opt/my apps/autono'", "serve", "--read-only"}) {
		t.Fatalf("%q", args)
	}
	for _, opt := range []string{"BatchMode=yes", "StrictHostKeyChecking=yes", "ServerAliveInterval=15", "ConnectTimeout=10"} {
		if i := slices.Index(args, opt); i < 1 || args[i-1] != "-o" || i > at {
			t.Errorf("no -o %s: %q", opt, args)
		}
	}
	if strings.Contains(strings.Join(args, " "), "Control") {
		t.Errorf("a shared connection: %q", args)
	}

	failing, _ := fakeSSH(t, "fail", "autono")
	_, err = dial(t, failing, nil)
	if !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "Host key verification failed") || !strings.Contains(err.Error(), "run `ssh me@homelab` yourself") {
		t.Fatalf("%v", err)
	}
}

func TestHelloTimeout(t *testing.T) {
	was := helloTimeout
	helloTimeout = 50 * time.Millisecond
	t.Cleanup(func() { helloTimeout = was })
	if _, err := dial(t, &fakeTransport{t: t, mute: true}, nil); !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "no answer") {
		t.Fatalf("%v", err)
	}
}

type pings struct {
	io.Writer
	sent atomic.Int64
}

func (p *pings) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte(`"type":"ping"`)) {
		p.sent.Add(1)
	}
	return p.Writer.Write(b)
}

func TestEventsAreNeverDropped(t *testing.T) {
	fromServer, toClient := io.Pipe()
	fromClient, toServer := io.Pipe()
	out := &pings{Writer: toClient}
	go func() {
		fakeServe(fromClient, out, time.Millisecond)
		_ = toClient.Close()
	}()
	end := func() { _ = toClient.Close(); _ = fromClient.Close() }
	c, err := dial(t, transportOf{&stream{Reader: fromServer, toServer: toServer, end: end}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if res, err := c.Do(context.Background(), "automations list", nil); err != nil || !strings.Contains(string(res.Output), "automations list") {
		t.Fatalf("an answer behind unread events: %v %+v", err, res)
	}
	sent := out.sent.Load()
	if sent < 5 {
		t.Fatalf("only %d pings sent", sent)
	}
	for got := int64(0); got < sent; {
		select {
		case m := <-c.Events():
			if m.Type == "ping" {
				got++
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%d of %d pings", got, sent)
		}
	}
}

type transportOf struct{ s io.ReadWriteCloser }

func (t transportOf) Dial() (io.ReadWriteCloser, error) { return t.s, nil }

type recorder struct {
	mu     sync.Mutex
	states []LinkState[status, note]
	events []message
	seen   chan struct{}
}

func newRecorder() *recorder { return &recorder{seen: make(chan struct{}, 100)} }

func (r *recorder) state(s LinkState[status, note]) {
	r.mu.Lock()
	r.states = append(r.states, s)
	r.mu.Unlock()
	r.seen <- struct{}{}
}

func (r *recorder) at(i int) LinkState[status, note] {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.states[i]
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.states)
}

func (r *recorder) message(m message) {
	r.mu.Lock()
	r.events = append(r.events, m)
	r.mu.Unlock()
}

func (r *recorder) waitFor(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		r.mu.Lock()
		var got []string
		for _, s := range r.states {
			got = append(got, s.State)
		}
		r.mu.Unlock()
		if len(got) >= len(want) {
			if !slices.Equal(got[:len(want)], want) {
				t.Fatalf("states %v, want %v", got, want)
			}
			return
		}
		select {
		case <-r.seen:
		case <-deadline:
			t.Fatalf("states %v, want %v", got, want)
		}
	}
}

type clock struct {
	mu    sync.Mutex
	now   time.Time
	reads int
}

func (c *clock) read() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	return c.now
}

func (c *clock) advance(d time.Duration) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	return c.reads
}

func (c *clock) readSince(t *testing.T, reads, more int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.mu.Lock()
		n := c.reads
		c.mu.Unlock()
		if n >= reads+more {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the link stopped checking")
		}
		time.Sleep(time.Millisecond)
	}
}

type sleeper struct {
	mu   sync.Mutex
	woke bool
}

func (s *sleeper) slept(time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	woke := s.woke
	s.woke = false
	return woke
}

func (s *sleeper) wake() {
	s.mu.Lock()
	s.woke = true
	s.mu.Unlock()
}

func runLink(t *testing.T, f *fakeTransport, slept func(time.Time) bool) (*recorder, *clock) {
	t.Helper()
	r := newRecorder()
	clk := &clock{now: time.Now()}
	l := NewLink(f, acmeOnly, r.state, r.message)
	l.Now, l.Check, l.MinBackoff, l.MaxBackoff = clk.read, 5*time.Millisecond, 10*time.Millisecond, 80*time.Millisecond
	if slept != nil {
		l.Slept = slept
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		l.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return r, clk
}

func TestLinkToAnIncompatibleVersion(t *testing.T) {
	newer := Hello{App: app, BundleID: bundleID, Version: "99.0.0", Protocol: Protocol + 1}
	r, _ := runLink(t, &fakeTransport{t: t, hello: &newer}, nil)
	r.waitFor(t, Incompatible)
	if s := r.at(0); s.Hello == nil || s.Hello.Version != "99.0.0" {
		t.Fatalf("%+v", s)
	}
}

func TestLinkSilence(t *testing.T) {
	f := &fakeTransport{t: t}
	r, clk := runLink(t, f, nil)
	r.waitFor(t, Connected)
	clk.readSince(t, clk.advance(45*time.Second-time.Second), 3)
	if n := r.count(); n != 1 {
		t.Fatalf("%d state changes before the limit", n)
	}
	clk.advance(2 * time.Second)
	r.waitFor(t, Connected, Unreachable, Connected)
	if s := r.at(1); !strings.Contains(s.Problem, "no word") {
		t.Fatalf("%+v", s)
	}
}

func TestLinkWake(t *testing.T) {
	sl := &sleeper{}
	f := &fakeTransport{t: t}
	r, _ := runLink(t, f, sl.slept)
	r.waitFor(t, Connected)
	sl.wake()
	r.waitFor(t, Connected, Connected)
}

func TestLinkBacksOffFromAcceptThenDrop(t *testing.T) {
	f := &fakeTransport{t: t, drop: true}
	r, _ := runLink(t, f, nil)
	var at []time.Time
	for len(at) < 6 {
		select {
		case <-r.seen:
			at = append(at, time.Now())
		case <-time.After(5 * time.Second):
			t.Fatalf("%d connections", len(at))
		}
	}
	if gap := at[5].Sub(at[4]); gap < 70*time.Millisecond {
		t.Fatalf("reconnecting every %s", gap)
	}
}

func TestAFailedResponseSaysWhy(t *testing.T) {
	for _, c := range []struct {
		r    Response
		want string
	}{
		{Response{ExitCode: 1, Error: "Error: no such run\x1b[0m\n"}, "no such run[0m"},
		{Response{ExitCode: 2}, "it failed (exit 2)"},
	} {
		if err := c.r.Err(); err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v", c.r, err)
		}
	}
	if (Response{}).Err() != nil {
		t.Error("success failed")
	}
}
