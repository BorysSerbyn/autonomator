package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type daemonSocket struct {
	load      func() error
	judge     func() (*runstatus.Status, error)
	view      func(q StatusQuery, was *runstatus.Status) (*runstatus.Status, error)
	latest    func() (*runstatus.Status, <-chan struct{})
	ready     chan struct{}
	once      sync.Once
	changed   func(ctx context.Context)
	gatherAll func(ctx context.Context)
	apply     func(c StateChange) error
	answerOf  func(ctx context.Context, q question) (any, error)
	run       func(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error)
	stop      func(ctx context.Context, name string) (Stopped, error)
	catchUp   func(name string, backfill []time.Time) error

	dismissStream func(name string) error
	startedAt     time.Time

	requestPermission func(ctx context.Context, name string) (PermissionRequestFacts, error)
}

func (d *daemonSocket) listen(ctx context.Context, at SocketPath) error {
	if err := at.prepare(); err != nil {
		return err
	}
	path := at.Path
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	context.AfterFunc(ctx, func() { _ = l.Close(); _ = os.Remove(path) })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go d.serve(ctx, c)
		}
	}()
	return nil
}

func (d *daemonSocket) started() { d.once.Do(func() { close(d.ready) }) }

func (d *daemonSocket) serve(ctx context.Context, c net.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	context.AfterFunc(ctx, func() { _ = c.Close() })
	conn := serve.NewConn(c, c, serve.MaxRequest)
	hello := &serve.Hello{App: product.Name, BundleID: product.BundleID(), Version: product.Version, Protocol: serve.Protocol,
		StartedAt: d.startedAt}
	if conn.Send(remote.Message{Type: "hello", Hello: hello}) != nil {
		return
	}
	watching := false
	for {
		var req serve.Request
		if err := conn.Receive(&req); err != nil {
			return
		}
		res := d.answer(ctx, req, connLog{conn})
		if req.Command == askWatch && res.ExitCode == 0 && !watching {
			watching = true
			defer d.follow(ctx, conn, queryOf(req.Args))()
		}
		if conn.Send(remote.Message{Type: "response", Response: res}) != nil {
			return
		}
	}
}

func (d *daemonSocket) follow(ctx context.Context, conn *serve.Conn, v StatusQuery) (stop func()) {
	ctx, stop = context.WithCancel(ctx)
	go func() {
		<-d.ready
		var sent *runstatus.Status
		var last []byte
		for {
			_, changed := d.latest()
			s, err := d.view(v, sent)
			if err == nil && s != nil {
				msg := remote.Message{Type: "ping"}
				if b, _ := json.Marshal(s); string(b) != string(last) {
					msg, sent, last = remote.Message{Type: "status", Status: s}, s, b
				}
				if conn.Send(msg) != nil {
					return
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
		}
	}()
	return stop
}

func queryOf(args map[string]any) StatusQuery {
	var v StatusQuery
	if raw, err := json.Marshal(args); err == nil {
		_ = json.Unmarshal(raw, &v)
	}
	return v.normal()
}

func (d *daemonSocket) answer(ctx context.Context, req serve.Request, log io.Writer) *serve.Response {
	res := &serve.Response{ID: req.ID}
	var out any
	var err error
	select {
	case <-ctx.Done():
		err = ctx.Err()
	case <-d.ready:
	}
	switch {
	case err != nil:
	case req.Command == askStatus:
		q := queryOf(req.Args)
		if q.Check {
			d.gatherAll(ctx)
		}
		out, err = d.view(q, nil)
	case req.Command == askWatch:
		v := queryOf(req.Args)
		_, err = d.view(v, nil)
	case req.Command == askChanged:
		err = d.load()
		d.changed(ctx)
		if err == nil {
			out, err = d.judge()
		}
	case req.Command == askApply:
		var c StateChange
		if c, err = changeOf(req.Args); err == nil {
			err = d.apply(c)
		}
	case req.Command == askQuestion:
		var q question
		if q, err = questionOf(req.Args); err == nil {
			out, err = d.answerOf(ctx, q)
		}
	case req.Command == askRun:
		var q RunAsked
		var raw []byte
		if raw, err = json.Marshal(req.Args["run"]); err == nil {
			if err = json.Unmarshal(raw, &q); err == nil {
				out, err = d.run(ctx, q, log)
			}
		}
	case req.Command == askStop:
		name, _ := req.Args["name"].(string)
		out, err = d.stop(ctx, name)
	case req.Command == askDismissStream:
		name, _ := req.Args["name"].(string)
		err = d.dismissStream(name)
	case req.Command == askCatchUp:
		name, _ := req.Args["name"].(string)
		var backfill []time.Time
		if raw, err2 := json.Marshal(req.Args["backfill"]); err2 == nil {
			_ = json.Unmarshal(raw, &backfill)
		}
		err = d.catchUp(name, backfill)
	case req.Command == askPermission:
		name, _ := req.Args["name"].(string)
		out, err = d.requestPermission(ctx, name)
	default:
		err = errors.New("the daemon doesn't answer " + req.Command)
	}
	if err == nil {
		res.Output, err = json.Marshal(out)
	}
	if err != nil {
		res.ExitCode, res.Error = 1, err.Error()
	}
	return res
}

func (l Layout) DaemonSocket() SocketPath {
	path := l.in("daemon.sock")
	if len(path) <= socketPathMax {
		return SocketPath{Path: path}
	}
	sum := sha256.Sum256([]byte(path))
	dir := filepath.Join(os.TempDir(), product.Command+"-"+hex.EncodeToString(sum[:6]))
	return SocketPath{Path: filepath.Join(dir, "daemon.sock"), private: dir}
}

const socketPathMax = 100

type SocketPath struct {
	Path    string
	private string
}

func (p SocketPath) Dial() (io.ReadWriteCloser, error) {
	if err := p.ours(); err != nil {
		return nil, err
	}
	return net.Dial("unix", p.Path)
}

func (p SocketPath) prepare() error {
	if p.private == "" {
		return nil
	}
	if err := os.Mkdir(p.private, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return p.ours()
}

func (p SocketPath) ours() error {
	if p.private == "" {
		return nil
	}
	info, err := os.Lstat(p.private)
	if err == nil && !info.IsDir() {
		err = errors.New("it isn't a folder")
	}
	if err == nil {
		err = os.Chmod(p.private, 0o700)
	}
	if err != nil {
		return fmt.Errorf("the daemon's socket folder %s isn't this user's own: %w", p.private, err)
	}
	return nil
}
