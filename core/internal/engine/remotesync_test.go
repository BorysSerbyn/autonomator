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
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type pipeRemote struct {
	core     Layout
	readOnly bool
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
	if p.readOnly {
		commands = commands[:4]
	}
	s := &remote.Server{In: requests{fromClient, p}, Out: toClient, RunStatus: p.core.RunStatus(), Notifications: p.core.Notifications(), ReadOnly: p.readOnly, Commands: commands,
		Poll: 20 * time.Millisecond, Ping: 50 * time.Millisecond, Run: p.run}
	go func() { _ = toClient.CloseWithError(s.Serve(context.Background())) }()
	return pipeConn{fromServer, toServer}, nil
}

func (p *pipeRemote) run(_ context.Context, command string, _ map[string]any, _ []string) (remote.Ran, error) {
	if command == "status" {
		b, err := os.ReadFile(p.core.RunStatus())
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

type requests struct {
	io.Reader
	p *pipeRemote
}

func (r requests) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if k := bytes.Count(b[:n], []byte(`"command":"`+remote.WindowCommand+`"`)); k > 0 {
		r.p.mu.Lock()
		r.p.asked[remote.WindowCommand] += k
		r.p.mu.Unlock()
	}
	return n, err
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
	was := RemoteTransport
	RemoteTransport = func(r config.RemoteCore) serve.Transport {
		if r.Destination != "me@homelab" {
			return refused{}
		}
		return p
	}
	t.Cleanup(func() { RemoteTransport = was })
	return p
}

func statusRemote(t *testing.T, a *App) (*runstatus.Status, *runstatus.Remote) {
	t.Helper()
	s, err := runstatus.Load(a.Layout.RunStatus())
	if err != nil || len(s.Remotes) == 0 {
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
	if err := a.Wake(); err != nil {
		t.Fatal(err)
	}
}

func reloaded(t *testing.T, a *App) *App {
	t.Helper()
	cur, err := Load(a.Layout.Config(), nil, secrets.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	return cur
}

func setSetup(t *testing.T, a *App, left ...string) {
	t.Helper()
	if err := runstatus.SetSetup(a.Layout.RunStatus(), left, time.Now()); err != nil {
		t.Fatal(err)
	}
}
