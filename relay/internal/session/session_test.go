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

	"github.com/BorysSerbyn/autonomator/relay/internal/fakeserve"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
	"github.com/BorysSerbyn/autonomator/relay/internal/wire"
)

func TestASessionAsksAndHears(t *testing.T) {
	serve := fakeserve.New()
	heard := make(chan wire.Message, 1)
	c, err := session.Dial(context.Background(), serve, func(m wire.Message) { heard <- m })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if c.Hello.App != "Autonomator" || !c.Hello.ReadOnly {
		t.Fatalf("%+v", c.Hello)
	}
	var rows []wire.Routine
	if err := c.Do(context.Background(), "routines list", map[string]any{"kind": "all"}, &rows); err != nil || rows[0].ScheduleText != "Every hour" {
		t.Fatalf("%+v %v", rows, err)
	}
	serve.Set(func(s *fakeserve.Serve) { s.Failures["runs"] = "no such routine" })
	if err := c.Do(context.Background(), "runs", nil, &struct{}{}); err == nil || err.Error() != "no such routine" {
		t.Fatalf("failure: %v", err)
	}
	serve.Send(wire.Message{Type: "ping"})
	if m := <-heard; m.Type != "ping" {
		t.Fatalf("%+v", m)
	}
	serve.Drop()
	<-c.Done()
	if err := c.Do(context.Background(), "status", nil, &struct{}{}); !errors.Is(err, session.ErrUnreachable) {
		t.Fatalf("after the end: %v", err)
	}
}

// A session that could do more than read is refused, as is another protocol
// or a Windows core; read-only comes from the core's hello, never from what
// the relay asks.
func TestOnlyReadOnlySessionsOnTheProtocol(t *testing.T) {
	var notReadOnly *session.NotReadOnlyError
	var incompatible *session.IncompatibleError
	for name, c := range map[string]struct {
		change func(*wire.Hello)
		want   any
	}{
		"full":     {func(h *wire.Hello) { h.ReadOnly = false }, &notReadOnly},
		"protocol": {func(h *wire.Hello) { h.Protocol = 2 }, &incompatible},
		"windows":  {func(h *wire.Hello) { h.OS = "windows" }, &incompatible},
	} {
		serve := fakeserve.New()
		c.change(&serve.Hello)
		if _, err := session.Dial(context.Background(), serve, nil); !errors.As(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type link struct {
	mu     sync.Mutex
	states []session.State
}

func (l *link) on(s session.State) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.states = append(l.states, s)
}

func (l *link) wait(t *testing.T, n int) []session.State {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		got := append([]session.State(nil), l.states...)
		l.mu.Unlock()
		if len(got) >= n {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%d states, wanted %d", len(l.states), n)
	return nil
}

func quick(t *testing.T, tr session.Transport, l *link) context.CancelFunc {
	ln := session.NewLink(tr, l.on, func(wire.Message) {})
	ln.Silence, ln.Check, ln.MinBackoff, ln.MaxBackoff = 60*time.Millisecond, 10*time.Millisecond, 5*time.Millisecond, 20*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { ln.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return cancel
}

// The link reconnects as a session drops, says unreachable only when an
// attempt fails or the core is silent too long, and backs off.
func TestTheLinkKeepsTheSession(t *testing.T) {
	serve := fakeserve.New()
	l := &link{}
	quick(t, serve, l)
	if s := l.wait(t, 1)[0]; s.State != session.Connected || s.Client == nil {
		t.Fatalf("%+v", s)
	}
	serve.Set(func(s *fakeserve.Serve) { s.Unreachable = errors.New("connection refused") })
	serve.Drop()
	if s := l.wait(t, 2)[1]; s.State != session.Unreachable || !strings.Contains(s.Problem, "connection refused") {
		t.Fatalf("%+v", s)
	}
	dials := serve.Dials()
	time.Sleep(100 * time.Millisecond)
	if n := serve.Dials() - dials; n < 2 || n > 7 {
		t.Errorf("%d attempts in 100ms, backing off up to 20ms", n)
	}
	if len(l.wait(t, 2)) != 2 {
		t.Error("the same failure was reported again")
	}
	serve.Set(func(s *fakeserve.Serve) { s.Unreachable = nil })
	if s := l.wait(t, 3)[2]; s.State != session.Connected {
		t.Fatalf("%+v", s)
	}
	if s := l.wait(t, 4)[3]; s.State != session.Unreachable || !strings.Contains(s.Problem, "no word from it") {
		t.Fatalf("silence: %+v", s)
	}
}

func TestTheLinkSaysWhyACoreIsIncompatible(t *testing.T) {
	serve := fakeserve.New()
	serve.Hello.ReadOnly = false
	l := &link{}
	quick(t, serve, l)
	if s := l.wait(t, 1)[0]; s.State != session.Incompatible || !strings.Contains(s.Problem, "read-only") || s.Hello == nil {
		t.Fatalf("%+v", s)
	}
}

// Every connection checks again: a key no longer restricted is refused.
func TestTheLinkRefusesAPlainKey(t *testing.T) {
	serve := fakeserve.New()
	serve.Plain = true
	l := &link{}
	quick(t, serve, l)
	if s := l.wait(t, 1)[0]; s.State != session.Incompatible || !strings.Contains(s.Problem, "isn't restricted to `serve --read-only`") || s.Hello != nil {
		t.Fatalf("%+v", s)
	}
}

// ssh runs with the relay's own key and known_hosts, never asking, and asks
// only for `true`; an unknown host key fails with the command that accepts it.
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
	_, err := session.Dial(context.Background(), s, nil)
	if err == nil || !strings.Contains(err.Error(), "accept its host key with `ssh -o UserKnownHostsFile=/state/known_hosts -o PreferredAuthentications=publickey me@homelab`") {
		t.Fatalf("%v", err)
	}
	stub("echo 'Permission denied (publickey).' >&2\nexit 255\n")
	if _, err := session.Dial(context.Background(), s, nil); err == nil || !strings.Contains(err.Error(), "Permission denied (publickey).; run `ssh -i") {
		t.Fatalf("%v", err)
	}

	// A plain key runs what the relay asks for, which serves nothing: refused.
	var notReadOnly *session.NotReadOnlyError
	stub("while [ \"$1\" != -- ]; do shift; done; shift 2; exec \"$@\"\n")
	if _, err := session.Dial(context.Background(), s, nil); !errors.As(err, &notReadOnly) || notReadOnly.Hello != nil {
		t.Fatalf("a plain key: %v", err)
	}
	// A forced command serves, whatever was asked for: accepted.
	var hello bytes.Buffer
	_ = json.Compact(&hello, fakeserve.Example("hello.message.json"))
	stub("printf '%s\\n' '" + hello.String() + "'\nexec cat >/dev/null\n")
	c, err := session.Dial(context.Background(), s, nil)
	if err != nil || !c.Hello.ReadOnly {
		t.Fatalf("a forced command: %v", err)
	}
	_ = c.Close()
}
