//go:build unix

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/config"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

type pipeRemote struct {
	core     Layout
	readOnly bool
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
	s := &remote.Server{In: requests{fromClient, p}, Out: toClient, RunStatus: p.core.RunStatus(), Notifications: p.core.Notifications(), ReadOnly: p.readOnly,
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

func (p *pipeRemote) revive() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = false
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
	RemoteTransport = func(r config.RemoteCore) remote.Transport {
		if r.Destination != "me@homelab" {
			return refused{}
		}
		return p
	}
	t.Cleanup(func() { RemoteTransport = was })
	return p
}

func runDaemon(t *testing.T, a *App) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.Daemon(ctx) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func modified(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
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
	cur, err := load(a.Layout.Config(), nil, secrets.NewMemory())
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

func TestDaemonKeepsRemotes(t *testing.T) {
	here, there := testApp(t), testApp(t)
	p := useRemote(t, there)
	if err := runstatus.Heartbeat(there.Layout.RunStatus(), time.Now(), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := runstatus.SetRemotes(there.Layout.RunStatus(), []runstatus.Remote{{Name: "here", State: runstatus.RemoteUnreachable, Since: time.Now()}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	setRemote(t, here, "me@homelab")
	stop := runDaemon(t, here)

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

	asked, written := p.ask("routines list"), modified(t, here.Layout.RemoteCache("homelab"))
	for range 8 {
		if err := runstatus.Heartbeat(there.Layout.RunStatus(), time.Now(), time.Hour); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	if n := p.ask("routines list"); n != asked {
		t.Fatalf("heartbeats refetched rows: %d, then %d", asked, n)
	}
	if !modified(t, here.Layout.RemoteCache("homelab")).Equal(written) {
		t.Fatal("pings rewrote the cache")
	}

	p.setRows("doctor", `{"ok":false,"findings":[{"area":"scheduler","subject":"setup","problem":"Sign in","fix":"autono setup"}]}`)
	setSetup(t, there, "Sign in")
	waitUntil(t, "its red", func() bool {
		s, r := statusRemote(t, here)
		return r.Health == runstatus.HealthError && s.Health == runstatus.HealthError && fromRemote(s)
	})
	waitUntil(t, "rows refetched", func() bool { return p.ask("routines list") > asked })
	if _, r := statusRemote(t, here); r.RowsRevision != 1 {
		t.Fatalf("unchanged rows bumped the revision: %+v", r)
	}
	s, _ = statusRemote(t, here)
	if found := reloaded(t, here).RemoteProblems(context.Background(), s.Remotes); len(found) != 1 || found[0].Subject != "homelab:setup" || found[0].Fix != "on homelab: autono setup" {
		t.Fatalf("its doctor: %+v", found)
	}

	p.setRows("routines list", `[{"name":"nightly"},{"name":"backup"}]`)
	p.setRows("watchers list", "!")
	setSetup(t, there)
	waitUntil(t, "the new rows, despite a list refused", func() bool {
		s, r := statusRemote(t, here)
		return r.RowsRevision == 2 && r.Health != runstatus.HealthError && !fromRemote(s) && strings.Contains(r.Problem, "watchers list failed: refused")
	})
	if c := readCache(t, here, "homelab"); compact(c.Rows["watchers"]) != `[]` {
		t.Fatalf("the refused list's last rows were lost: %+v", c.Rows)
	}
	p.setRows("watchers list", `[]`)
	setSetup(t, there, "again")
	waitUntil(t, "the problem cleared", func() bool {
		_, r := statusRemote(t, here)
		return r.Problem == "" && r.RowsRevision == 2
	})
	setSetup(t, there)

	stop()
	asked = p.ask("routines list")
	runDaemon(t, here)
	waitUntil(t, "rows refetched after a restart", func() bool { return p.ask("routines list") > asked })
	time.Sleep(200 * time.Millisecond)
	if _, r := statusRemote(t, here); r.State != runstatus.RemoteConnected || r.RowsRevision != 2 {
		t.Fatalf("a restart: %+v", r)
	}

	setRemote(t, here, "me@moved")
	waitUntil(t, "moved, unreachable", func() bool {
		s, r := statusRemote(t, here)
		return r != nil && r.State == runstatus.RemoteUnreachable && fromRemote(s)
	})
	if c := readCache(t, here, "homelab"); len(c.Rows["routines"]) == 0 {
		t.Fatalf("a replaced destination lost the last rows: %+v", c)
	}

	setRemote(t, here, "me@homelab")
	waitUntil(t, "back", func() bool {
		_, r := statusRemote(t, here)
		return r != nil && r.State == runstatus.RemoteConnected && r.RowsRevision == 2
	})
	p.kill()
	waitUntil(t, "unreachable", func() bool {
		s, r := statusRemote(t, here)
		return r.State == runstatus.RemoteUnreachable && s.Health == runstatus.HealthError && fromRemote(s)
	})
	s, r = statusRemote(t, here)
	if r.LastSeen == nil || r.Problem == "" {
		t.Fatalf("%+v", r)
	}
	if c := readCache(t, here, "homelab"); c.State != runstatus.RemoteUnreachable || len(c.Rows["routines"]) == 0 {
		t.Fatalf("the cache lost its last rows: %+v", c)
	}
	if found := reloaded(t, here).RemoteProblems(context.Background(), s.Remotes); len(found) != 1 || found[0].Subject != "homelab" || !strings.Contains(found[0].Fix, "ssh me@homelab") {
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
