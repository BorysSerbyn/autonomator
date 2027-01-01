//go:build unix

package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type pipeRemote struct {
	core     *App
	program  string
	status   atomic.Pointer[runstatus.Status]
	mu       sync.Mutex
	rows     map[string]string
	changed  chan struct{}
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
	commands := []string{"automations show", "notifications ack", "run"}
	running, _ := os.Stat(p.program)
	ctx, ended := context.WithCancel(context.Background())
	notes := make(chan *notifications.File)
	go asked(p.core).WatchOwnNotifications(ctx, func(f *notifications.File) {
		select {
		case notes <- f:
		case <-ctx.Done():
		}
	})
	s := &remote.Server{Executable: p.program, Running: running, In: fromClient, Out: toClient,
		Status:      pushes(ctx, p, p.status.Load),
		Automations: pushes(ctx, p, func() json.RawMessage { return json.RawMessage(p.rows["automations"]) }),
		Streams:     pushes(ctx, p, func() json.RawMessage { return json.RawMessage(p.rows["streams"]) }), Notifications: notes, Commands: commands,
		Poll: 20 * time.Millisecond, Ping: 50 * time.Millisecond, Run: p.run}
	go func() {
		defer ended()
		_ = toClient.CloseWithError(s.Serve(ctx))
	}()
	return pipeConn{fromServer, toServer}, nil
}

func (p *pipeRemote) run(_ context.Context, command string, _ map[string]any, _ []string) (remote.Ran, error) {
	if command == "status" {
		b, err := json.Marshal(p.status.Load())
		return remote.Ran{Stdout: b}, err
	}
	return remote.Ran{Stdout: []byte("[]")}, nil
}

func pushes[V any](ctx context.Context, p *pipeRemote, now func() V) <-chan V {
	each := make(chan V)
	go func() {
		for {
			p.mu.Lock()
			is, changed := now(), p.changed
			p.mu.Unlock()
			select {
			case each <- is:
			case <-ctx.Done():
				return
			}
			select {
			case <-changed:
			case <-ctx.Done():
				return
			}
		}
	}()
	return each
}

func (p *pipeRemote) hasChanged() {
	close(p.changed)
	p.changed = make(chan struct{})
}

type refused struct{}

func (refused) Dial() (io.ReadWriteCloser, error) { return nil, errors.New("no route to host") }

func (p *pipeRemote) setRows(list, rows string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rows[list] = rows
	p.hasChanged()
}

func (p *pipeRemote) replace(t *testing.T) {
	t.Helper()
	if err := errors.Join(os.WriteFile(p.program+".new", nil, 0o700), os.Rename(p.program+".new", p.program)); err != nil {
		t.Fatal(err)
	}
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
	pipelineOf(t, there)
	p := &pipeRemote{core: there, changed: make(chan struct{}), program: filepath.Join(t.TempDir(), "autono"),
		rows: map[string]string{"automations": `[{"name":"nightly"}]`, "streams": `[]`}}
	p.replace(t)
	setSetup(p)
	was := RemoteTransport
	RemoteTransport = func(r remote.Address, _ bool) serve.Transport {
		if r.Destination != "me@homelab" {
			return refused{}
		}
		return p
	}
	t.Cleanup(func() { RemoteTransport = was })
	return p
}

func following(t *testing.T, a *App) (pass func()) {
	t.Helper()
	g := a.graph
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	running := map[string]context.CancelFunc{}
	pass = func() {
		judgedOn(t, a, g, time.Now())
		follows := map[string]*remoteNode{}
		for n := range installed[*remoteNode](g) {
			if reads := evaluating.Now(n.streams[0].from); reads.needed {
				follows[reads.key] = n
			}
		}
		for key, stop := range running {
			if follows[key] == nil {
				stop()
				delete(running, key)
			}
		}
		for key, n := range follows {
			if running[key] != nil {
				continue
			}
			session, stop := context.WithCancel(ctx)
			running[key] = stop
			out, in := io.Pipe()
			lines := evaluating.Now(n.streams[0].from).lines
			wg.Go(func() { _ = in.CloseWithError(lines(session, "", in)) })
			wg.Go(func() {
				lines := bufio.NewScanner(out)
				lines.Buffer(nil, streams.MaxLine)
				for lines.Scan() {
					if ev, _, err := streams.ParseLine(lines.Bytes(), time.Now()); err == nil && ev != nil {
						hearOn(g, n, *ev)
					}
				}
			})
		}
	}
	t.Cleanup(func() { cancel(); wg.Wait() })
	pass()
	return pass
}

func statusRemote(t *testing.T, a *App) (*runstatus.Snapshot, *runstatus.Remote) {
	t.Helper()
	s := judgedOn(t, a, a.graph, time.Now())
	rs := ok(asked(a).Remotes())(t)
	if len(rs) == 0 {
		return s, nil
	}
	return s, &rs[0]
}

func fromRemote(s *runstatus.Snapshot) bool {
	for _, why := range s.Reaching() {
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

func publishedBy(a *App) Followed {
	if n := a.graph.remoteNode("homelab"); n != nil {
		return n.followed()
	}
	return Followed{}
}

func setRemote(t *testing.T, a *App, destination string) {
	t.Helper()
	if err := remote.Write(a.Layout.Remotes(), "homelab", remote.Address{Destination: destination, Command: "autono"}); err != nil {
		t.Fatal(err)
	}
	told(t, a)
}

func setSetup(p *pipeRemote, left ...string) {
	head := runstatus.Node{Key: "core", Status: runstatus.NodeStatus{Health: runstatus.HealthOK, Idling: true}, Below: []string{"backend", "automation:nightly"}}
	backend := runstatus.Node{Key: "backend", Name: "backend", Status: head.Status}
	nightly := runstatus.Node{Key: "automation:nightly", Name: "nightly", Status: head.Status}
	for _, step := range left {
		why := runstatus.Reason{Target: runstatus.Target{Action: "show-setup"}, Text: step, Health: runstatus.HealthError, Setup: true, Node: "backend"}
		head.Status.Health, backend.Status.Health = runstatus.HealthError, runstatus.HealthError
		head.ProblemsBelow, backend.Problems = append(head.ProblemsBelow, why), append(backend.Problems, why)
	}
	s := &runstatus.Status{SchemaVersion: runstatus.SchemaVersion, Nodes: []runstatus.Node{head, backend, nightly}}
	until := time.Now().Add(time.Hour)
	s.ValidUntil = &until
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status.Store(s)
	p.hasChanged()
}
