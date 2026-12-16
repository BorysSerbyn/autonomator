//go:build unix

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type pipeRemote struct {
	core     Layout
	status   atomic.Pointer[runstatus.Status]
	mu       sync.Mutex
	rows     map[string]string
	asked    map[string]int
	sessions []*io.PipeWriter
}

type pipeConn struct {
	io.Reader
	io.WriteCloser
}

func (p *pipeRemote) Dial() (io.ReadWriteCloser, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fromServer, toClient := io.Pipe()
	fromClient, toServer := io.Pipe()
	p.sessions = append(p.sessions, toClient)
	commands := []string{"status", "automations list", "streams list", "automations show", "notifications list", "notifications ack", "run", "doctor"}
	s := &remote.Server{In: fromClient, Out: toClient, Status: p.status.Load, Notifications: func() (*notifications.File, error) { return p.core.notes("") }, Commands: commands,
		Poll: 20 * time.Millisecond, Ping: 50 * time.Millisecond, Run: p.run}
	go func() { _ = toClient.CloseWithError(s.Serve(context.Background())) }()
	return pipeConn{fromServer, toServer}, nil
}

func (p *pipeRemote) run(_ context.Context, command string, _ map[string]any, _ []string) (remote.Ran, error) {
	if command == "status" {
		b, err := json.Marshal(p.status.Load())
		return remote.Ran{Stdout: b}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked[command]++
	if p.rows[command] == "!" {
		return remote.Ran{ExitCode: 1, Stderr: "refused"}, nil
	}
	return remote.Ran{Stdout: []byte(p.rows[command])}, nil
}

type refused struct{}

func (refused) Dial() (io.ReadWriteCloser, error) { return nil, errors.New("no route to host") }

func (p *pipeRemote) ask(command string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[command]
}

func (p *pipeRemote) setRows(command, rows string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rows[command] = rows
}

func (p *pipeRemote) drop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, w := range p.sessions {
		_ = w.CloseWithError(errors.New("killed"))
	}
}

func useRemote(t *testing.T, there *App) *pipeRemote {
	t.Helper()
	p := &pipeRemote{core: there.Layout, asked: map[string]int{},
		rows: map[string]string{"automations list": `[{"name":"nightly"}]`, "streams list": `[]`}}
	setSetup(p)
	was := RemoteTransport
	RemoteTransport = func(r config.RemoteCore, _ bool) serve.Transport {
		if r.Destination != "me@homelab" {
			return refused{}
		}
		return p
	}
	t.Cleanup(func() { RemoteTransport = was })
	return p
}

var keepers sync.Map

func statusRemote(t *testing.T, a *App) (*runstatus.Status, *runstatus.Remote) {
	t.Helper()
	g := newGraph()
	if k, ok := keepers.Load(a.Layout.Data()); ok {
		g.remotes = k.(*remoteKeeper).list
	}
	s := judgedOn(t, reloaded(t, a), g, time.Now())
	if len(s.Remotes) == 0 {
		return s, nil
	}
	return s, &s.Remotes[0]
}

func fromRemote(s *runstatus.Status) bool {
	for _, why := range s.Reasons {
		if why.Remote != "" {
			return true
		}
	}
	return false
}

func compact(raw json.RawMessage) string {
	var b bytes.Buffer
	_ = json.Compact(&b, raw)
	return b.String()
}

func readCache(t *testing.T, a *App, name string) RemoteCache {
	t.Helper()
	var c RemoteCache
	if b, err := os.ReadFile(a.Layout.RemoteCache(name)); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func setRemote(t *testing.T, a *App, destination string) {
	t.Helper()
	if err := config.SetRemote(a.Layout.Config(), "homelab", config.RemoteCore{Destination: destination, Command: "autono"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Changed(); err != nil {
		t.Fatal(err)
	}
}

func setSetup(p *pipeRemote, left ...string) {
	s := &runstatus.Status{Setup: len(left)}
	for _, step := range left {
		s.Reasons = append(s.Reasons, runstatus.Reason{Target: runstatus.Target{Action: "show-setup"}, Text: step, Health: runstatus.HealthError, Setup: true})
	}
	now := time.Now()
	p.status.Store(runstatus.Next(p.status.Load(), s, now, now.Add(time.Hour)))
}
