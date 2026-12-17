package session_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/serve"
	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

func TestASessionAsksAndHears(t *testing.T) {
	fake := fakeserve.New()
	c, err := session.Dial(context.Background(), fake)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if c.Hello.App != "Autonomator" || !c.Hello.ReadOnlyKey {
		t.Fatalf("%+v", c.Hello)
	}
	var rows []wire.HookView
	if err := session.Ask(context.Background(), c, "automations list", nil, &rows); err != nil || rows[0].When != "Every hour" {
		t.Fatalf("%+v %v", rows, err)
	}
	fake.Set(func(s *fakeserve.Serve) { s.Failures["runs"] = "no such routine" })
	if err := session.Ask(context.Background(), c, "runs", nil, &struct{}{}); err == nil || err.Error() != "no such routine" {
		t.Fatalf("failure: %v", err)
	}
	for _, want := range []string{"replay", "rows", "status"} {
		if m := <-c.Events(); m.Type != want {
			t.Fatalf("not %s: %+v", want, m)
		}
	}
	fake.Send(wire.Message{Type: "ping"})
	if m := <-c.Events(); m.Type != "ping" {
		t.Fatalf("%+v", m)
	}
	fake.Drop()
	<-c.Done()
	if err := session.Ask(context.Background(), c, "status", nil, &struct{}{}); !errors.Is(err, serve.ErrUnreachable) {
		t.Fatalf("after the end: %v", err)
	}
}

func TestOnlyReadOnlySessionsOnTheProtocol(t *testing.T) {
	var incompatible *serve.IncompatibleError
	for name, change := range map[string]func(*serve.Hello){
		"full":     func(h *serve.Hello) { h.ReadOnlyKey = false },
		"protocol": func(h *serve.Hello) { h.Protocol = 2 },
		"windows":  func(h *serve.Hello) { h.OS = "windows" },
	} {
		fake := fakeserve.New()
		change(&fake.Hello)
		_, err := session.Dial(context.Background(), fake)
		if !errors.As(err, &incompatible) || (name == "full") != (session.NotReadOnly(err) != nil) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type link struct {
	mu     sync.Mutex
	states []wire.LinkState
}

func (l *link) on(s wire.LinkState) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.states = append(l.states, s)
}

func (l *link) wait(t *testing.T, n int) []wire.LinkState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		got := append([]wire.LinkState(nil), l.states...)
		l.mu.Unlock()
		if len(got) >= n {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%d states, wanted %d", len(l.states), n)
	return nil
}

func quick(t *testing.T, tr serve.Transport, l *link) context.CancelFunc {
	ln := session.NewLink(tr, l.on, func(wire.Message) {})
	ln.Silence, ln.Check, ln.MinBackoff, ln.MaxBackoff = 60*time.Millisecond, 10*time.Millisecond, 5*time.Millisecond, 20*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { ln.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return cancel
}

func TestTheLinkKeepsTheSession(t *testing.T) {
	fake := fakeserve.New()
	l := &link{}
	quick(t, fake, l)
	if s := l.wait(t, 1)[0]; s.State != serve.Connected || s.Client == nil {
		t.Fatalf("%+v", s)
	}
	fake.Set(func(s *fakeserve.Serve) { s.Unreachable = errors.New("connection refused") })
	fake.Drop()
	if s := l.wait(t, 2)[1]; s.State != serve.Unreachable || !strings.Contains(s.Problem, "connection refused") {
		t.Fatalf("%+v", s)
	}
	dials := fake.Dials()
	time.Sleep(100 * time.Millisecond)
	if n := fake.Dials() - dials; n < 2 || n > 7 {
		t.Errorf("%d attempts in 100ms, backing off up to 20ms", n)
	}
	if len(l.wait(t, 2)) != 2 {
		t.Error("the same failure was reported again")
	}
	fake.Set(func(s *fakeserve.Serve) { s.Unreachable = nil })
	if s := l.wait(t, 3)[2]; s.State != serve.Connected {
		t.Fatalf("%+v", s)
	}
	if s := l.wait(t, 4)[3]; s.State != serve.Unreachable || !strings.Contains(s.Problem, "no word from it") {
		t.Fatalf("silence: %+v", s)
	}
}

func TestTheLinkSaysWhyACoreIsIncompatible(t *testing.T) {
	fake := fakeserve.New()
	fake.Hello.ReadOnlyKey = false
	l := &link{}
	quick(t, fake, l)
	if s := l.wait(t, 1)[0]; s.State != serve.Incompatible || !strings.Contains(s.Problem, "read-only") || s.Hello == nil {
		t.Fatalf("%+v", s)
	}
}

func TestTheLinkRefusesAPlainKey(t *testing.T) {
	fake := fakeserve.New()
	fake.Plain = true
	l := &link{}
	quick(t, fake, l)
	if s := l.wait(t, 1)[0]; s.State != serve.Incompatible || !strings.Contains(s.Problem, "isn't restricted to `serve --read-only`") || s.Hello != nil {
		t.Fatalf("%+v", s)
	}
}

func TestSSH(t *testing.T) {
	s := session.SSH{Key: "/state/id_ed25519", KnownHosts: "/state/known_hosts", Destination: "me@homelab"}
	want := "-i /state/id_ed25519 -o UserKnownHostsFile=/state/known_hosts -o IdentitiesOnly=yes -o BatchMode=yes " +
		"-o StrictHostKeyChecking=yes -o ConnectTimeout=10 -o ServerAliveInterval=15 -- me@homelab true"
	if got := strings.Join(s.Args(), " "); got != want {
		t.Fatalf("%s", got)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	stub := func(script string) { _ = os.WriteFile(filepath.Join(bin, "ssh"), []byte("#!/bin/sh\n"+script), 0o755) }
	stub("echo 'Host key verification failed.' >&2\nexit 255\n")
	_, err := session.Dial(context.Background(), s)
	if err == nil || !strings.Contains(err.Error(), "accept its host key with `ssh -o UserKnownHostsFile=/state/known_hosts -o PreferredAuthentications=publickey me@homelab`") {
		t.Fatalf("%v", err)
	}
	stub("echo 'Permission denied (publickey).' >&2\nexit 255\n")
	if _, err := session.Dial(context.Background(), s); err == nil || !strings.Contains(err.Error(), "Permission denied (publickey).; run `ssh -i") {
		t.Fatalf("%v", err)
	}

	stub("while [ \"$1\" != -- ]; do shift; done; shift 2; exec \"$@\"\n")
	var plain *serve.IncompatibleError
	if _, err := session.Dial(context.Background(), s); !errors.As(err, &plain) || session.NotReadOnly(err) == nil || plain.Theirs != nil {
		t.Fatalf("a plain key: %v", err)
	}
	var hello bytes.Buffer
	_ = json.Compact(&hello, fakeserve.Example("hello.message.json"))
	stub("printf '%s\\n' '" + hello.String() + "'\nexec cat >/dev/null\n")
	c, err := session.Dial(context.Background(), s)
	if err != nil || !c.Hello.ReadOnlyKey {
		t.Fatalf("a forced command: %v", err)
	}
	_ = c.Close()
}
