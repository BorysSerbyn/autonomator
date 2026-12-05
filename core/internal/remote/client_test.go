package remote

import (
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
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const fakeSSHEnv, fakeSSHArgs = "REMOTE_TEST_FAKE_SSH", "REMOTE_TEST_FAKE_SSH_ARGS"

func TestMain(m *testing.M) {
	switch os.Getenv(fakeSSHEnv) {
	case "serve":
		b, _ := json.Marshal(os.Args[1:])
		_ = os.WriteFile(os.Getenv(fakeSSHArgs), b, 0o600)
		dir, _ := os.MkdirTemp("", "fake-ssh-")
		srv := &Server{In: os.Stdin, Out: os.Stdout, RunStatus: filepath.Join(dir, "s.json"), Notifications: filepath.Join(dir, "n.json"),
			Poll: time.Hour, Ping: time.Hour, Run: answering(`["served"]`)}
		_ = srv.Serve(context.Background())
		_ = os.RemoveAll(dir)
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
	if f.hello != nil {
		go func() {
			b, _ := json.Marshal(Message{Type: "hello", Hello: f.hello})
			_, _ = toClient.Write(append(b, '\n'))
			_, _ = io.Copy(io.Discard, fromClient)
		}()
		return &stream{Reader: fromServer, toServer: toServer, end: end}, nil
	}
	dir := f.t.TempDir()
	srv := &Server{In: fromClient, Out: toClient, RunStatus: filepath.Join(dir, "run-status.json"),
		Notifications: filepath.Join(dir, "notifications.json"), Poll: time.Hour, Ping: time.Hour,
		Run: func(_ context.Context, command string, args map[string]any, _ []string) (Ran, error) {
			b, _ := json.Marshal(map[string]any{"command": command, "args": args})
			return Ran{Stdout: b}, nil
		}}
	go func() {
		_ = srv.Serve(context.Background())
		end()
	}()
	return &stream{Reader: fromServer, toServer: toServer, end: end}, nil
}

func (f *fakeTransport) kill() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions[len(f.sessions)-1]()
}

func TestClient(t *testing.T) {
	ctx := context.Background()
	c, err := Dial(ctx, &fakeTransport{t: t})
	if err != nil {
		t.Fatal(err)
	}
	if c.Hello.BundleID != product.BundleID() || c.Hello.Protocol != Protocol {
		t.Fatalf("%+v", c.Hello)
	}
	var wg sync.WaitGroup
	for _, routine := range []string{"a", "b", "c"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := c.Do(ctx, "routines show", map[string]any{"routine": routine})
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
	if res, err := Once(ctx, &fakeTransport{t: t}, "runs", nil); err != nil || !strings.Contains(string(res.Output), `"runs"`) {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestDialErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := Dial(ctx, &fakeTransport{t: t, fail: func(int) bool { return true }}); !errors.Is(err, ErrUnreachable) {
		t.Errorf("refused: %v", err)
	}
	other := Hello{App: "Other", BundleID: "com.example.other", Version: "9.0.0", Protocol: Protocol}
	var incompatible *IncompatibleError
	if _, err := Dial(ctx, &fakeTransport{t: t, hello: &other}); !errors.As(err, &incompatible) || !strings.Contains(err.Error(), "Other 9.0.0") {
		t.Errorf("another app: %v", err)
	}
	newer := Hello{App: product.Name, BundleID: product.BundleID(), Version: "99.0.0", Protocol: Protocol + 1}
	if _, err := Dial(ctx, &fakeTransport{t: t, hello: &newer}); !errors.As(err, &incompatible) || incompatible.Theirs.Protocol != Protocol+1 {
		t.Errorf("another protocol: %v", err)
	}
}

func fakeSSH(t *testing.T, mode string) (Command, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(t.TempDir(), "args.json")
	ssh := SSH(exe, "me@homelab", "/opt/autono/autono", true, filepath.Join(t.TempDir(), "ssh"))
	ssh.Env = []string{fakeSSHEnv + "=" + mode, fakeSSHArgs + "=" + argsFile}
	return ssh, argsFile
}

func TestSSH(t *testing.T) {
	ssh, argsFile := fakeSSH(t, "serve")
	res, err := Once(context.Background(), ssh, "routines list", nil)
	if err != nil || string(res.Output) != `["served"]` {
		t.Fatalf("%v %+v", err, res)
	}
	var args []string
	raw, err := os.ReadFile(argsFile)
	if err != nil || json.Unmarshal(raw, &args) != nil {
		t.Fatalf("%v %s", err, raw)
	}
	at := slices.Index(args, "--")
	if at < 0 || !slices.Equal(args[at:], []string{"--", "me@homelab", "/opt/autono/autono", "serve", "--read-only"}) {
		t.Fatalf("%q", args)
	}
	for _, opt := range []string{"BatchMode=yes", "StrictHostKeyChecking=yes", "ServerAliveInterval=15"} {
		if i := slices.Index(args, opt); i < 1 || args[i-1] != "-o" || i > at {
			t.Errorf("no -o %s: %q", opt, args)
		}
	}
	if (len(controlOptions("x")) > 0) != strings.Contains(strings.Join(args, " "), "ControlPath=") {
		t.Errorf("control options: %q", args)
	}

	failing, _ := fakeSSH(t, "fail")
	_, err = Once(context.Background(), failing, "status", nil)
	if !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "Host key verification failed") || !strings.Contains(err.Error(), "run `ssh me@homelab` yourself") {
		t.Fatalf("%v", err)
	}
}

type recorder struct {
	mu     sync.Mutex
	states []LinkState
	events []Message
	seen   chan struct{}
}

func newRecorder() *recorder { return &recorder{seen: make(chan struct{}, 100)} }

func (r *recorder) state(s LinkState) {
	r.mu.Lock()
	r.states = append(r.states, s)
	r.mu.Unlock()
	r.seen <- struct{}{}
}

func (r *recorder) at(i int) LinkState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.states[i]
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.states)
}

func (r *recorder) message(m Message) {
	r.mu.Lock()
	r.events = append(r.events, m)
	r.mu.Unlock()
}

func (r *recorder) waitFor(t *testing.T, want ...runstatus.RemoteState) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		r.mu.Lock()
		var got []runstatus.RemoteState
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
	mu  sync.Mutex
	now time.Time
}

func (c *clock) read() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func runLink(t *testing.T, f *fakeTransport, slept func(time.Time) bool) (*recorder, *clock) {
	t.Helper()
	r := newRecorder()
	clk := &clock{now: time.Now()}
	l := NewLink(f, r.state, r.message)
	l.now, l.check, l.minBackoff, l.maxBackoff = clk.read, 5*time.Millisecond, 10*time.Millisecond, 40*time.Millisecond
	if slept != nil {
		l.slept = slept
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

func TestLinkReconnects(t *testing.T) {
	f := &fakeTransport{t: t, fail: func(n int) bool { return n == 1 || n == 3 }}
	r, _ := runLink(t, f, nil)
	connected, unreachable := runstatus.RemoteConnected, runstatus.RemoteUnreachable
	r.waitFor(t, unreachable, connected)
	f.kill()
	r.waitFor(t, unreachable, connected, unreachable, connected)
	if s := r.at(2); !strings.Contains(s.Problem, "connection refused") {
		t.Fatalf("%+v", s)
	}
}

func TestLinkDropRetriesBeforeUnreachable(t *testing.T) {
	f := &fakeTransport{t: t}
	r, _ := runLink(t, f, nil)
	r.waitFor(t, runstatus.RemoteConnected)
	f.kill()
	r.waitFor(t, runstatus.RemoteConnected, runstatus.RemoteConnected)
}

func TestLinkSilence(t *testing.T) {
	f := &fakeTransport{t: t}
	r, clk := runLink(t, f, nil)
	r.waitFor(t, runstatus.RemoteConnected)
	clk.advance(silenceLimit - time.Second)
	time.Sleep(30 * time.Millisecond)
	if n := r.count(); n != 1 {
		t.Fatalf("%d state changes before the limit", n)
	}
	clk.advance(2 * time.Second)
	r.waitFor(t, runstatus.RemoteConnected, runstatus.RemoteUnreachable, runstatus.RemoteConnected)
	if s := r.at(1); !strings.Contains(s.Problem, "no word") {
		t.Fatalf("%+v", s)
	}
}

func TestLinkWake(t *testing.T) {
	var mu sync.Mutex
	asleep := false
	slept := func(time.Time) bool {
		mu.Lock()
		defer mu.Unlock()
		was := asleep
		asleep = false
		return was
	}
	wake := func() {
		mu.Lock()
		asleep = true
		mu.Unlock()
	}
	f := &fakeTransport{t: t}
	r, _ := runLink(t, f, slept)
	r.waitFor(t, runstatus.RemoteConnected)
	wake()
	r.waitFor(t, runstatus.RemoteConnected, runstatus.RemoteConnected)

	f.mu.Lock()
	next := f.dials + 1
	f.fail = func(n int) bool { return n == next }
	f.mu.Unlock()
	wake()
	r.waitFor(t, runstatus.RemoteConnected, runstatus.RemoteConnected, runstatus.RemoteUnreachable)
}
