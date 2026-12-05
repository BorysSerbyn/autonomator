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
)

type pipeRemote struct {
	core     Layout
	mu       sync.Mutex
	down     bool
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
	if p.down {
		return nil, errors.New("connection refused")
	}
	fromServer, toClient := io.Pipe()
	fromClient, toServer := io.Pipe()
	p.sessions = append(p.sessions, toClient)
	s := &remote.Server{In: fromClient, Out: toClient, RunStatus: p.core.RunStatus(), Notifications: p.core.Notifications(),
		Poll: 20 * time.Millisecond, Ping: time.Second, Run: p.run}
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
	return remote.Ran{Stdout: []byte(p.rows[command])}, nil
}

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

func (p *pipeRemote) kill() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = true
	for _, w := range p.sessions {
		_ = w.CloseWithError(errors.New("killed"))
	}
}

func useRemote(t *testing.T, there *App) *pipeRemote {
	t.Helper()
	p := &pipeRemote{core: there.Layout, asked: map[string]int{},
		rows: map[string]string{"routines list": `[{"name":"nightly"}]`, "hooks list": `[]`, "watchers list": `[]`}}
	was := RemoteTransport
	RemoteTransport = func(config.RemoteCore) remote.Transport { return p }
	t.Cleanup(func() { RemoteTransport = was })
	return p
}

func runDaemon(t *testing.T, a *App) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Daemon(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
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

func TestDaemonKeepsRemotes(t *testing.T) {
	here, there := testApp(t), testApp(t)
	p := useRemote(t, there)
	if err := runstatus.Heartbeat(there.Layout.RunStatus(), time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := runstatus.SetRemotes(there.Layout.RunStatus(), []runstatus.Remote{{Name: "here", State: runstatus.RemoteUnreachable, Since: time.Now()}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := config.SetRemote(here.Layout.Config(), "homelab", config.RemoteCore{Destination: "me@homelab", Command: "autono"}); err != nil {
		t.Fatal(err)
	}
	runDaemon(t, here)

	waitUntil(t, "the remote's rows", func() bool {
		_, r := statusRemote(t, here)
		return r != nil && r.State == runstatus.RemoteConnected && r.RowsRevision == 1
	})
	s, r := statusRemote(t, here)
	if !r.SchedulerAlive || r.Health == runstatus.HealthError || fromRemote(s) || r.LastSeen != nil {
		t.Fatalf("its own red, or its remotes', fed back: %+v %+v", s.Reasons, r)
	}
	c := readCache(t, here, "homelab")
	if c.Hello == nil || c.Status == nil || c.Status.Remotes != nil || compact(c.Rows["routines"]) != `[{"name":"nightly"}]` || c.LastSeen == nil {
		t.Fatalf("cache: %+v", c)
	}

	asked := p.ask("routines list")
	for range 5 {
		if err := runstatus.Heartbeat(there.Layout.RunStatus(), time.Now(), time.Hour); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	if n := p.ask("routines list"); n != asked {
		t.Fatalf("heartbeats refetched rows: %d, then %d", asked, n)
	}

	if err := runstatus.SetSetup(there.Layout.RunStatus(), []string{"Sign in"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "its red", func() bool {
		s, r := statusRemote(t, here)
		return r.Health == runstatus.HealthError && s.Health == runstatus.HealthError && fromRemote(s)
	})
	waitUntil(t, "rows refetched", func() bool { return p.ask("routines list") > asked })
	if _, r := statusRemote(t, here); r.RowsRevision != 1 {
		t.Fatalf("unchanged rows bumped the revision: %+v", r)
	}

	p.setRows("routines list", `[{"name":"nightly"},{"name":"backup"}]`)
	if err := runstatus.SetSetup(there.Layout.RunStatus(), nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the new rows", func() bool {
		s, r := statusRemote(t, here)
		return r.RowsRevision == 2 && r.Health != runstatus.HealthError && !fromRemote(s)
	})

	p.kill()
	waitUntil(t, "unreachable", func() bool {
		s, r := statusRemote(t, here)
		return r.State == runstatus.RemoteUnreachable && s.Health == runstatus.HealthError && fromRemote(s)
	})
	if _, r := statusRemote(t, here); r.LastSeen == nil || r.Problem == "" {
		t.Fatalf("%+v", r)
	}
	if c := readCache(t, here, "homelab"); c.State != runstatus.RemoteUnreachable || len(c.Rows["routines"]) == 0 {
		t.Fatalf("the cache lost its last rows: %+v", c)
	}
	if found := here.RemoteProblems(func() []runstatus.Remote { s, _ := statusRemote(t, here); return s.Remotes }()); len(found) != 1 || found[0].Remote != "homelab" {
		t.Fatalf("%+v", found)
	}

	if _, err := config.RemoveRemote(here.Layout.Config(), "homelab"); err != nil {
		t.Fatal(err)
	}
	if err := here.Wake(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the remote gone", func() bool {
		s, r := statusRemote(t, here)
		_, err := os.Stat(here.Layout.RemoteCache("homelab"))
		return r == nil && !fromRemote(s) && os.IsNotExist(err)
	})
}
