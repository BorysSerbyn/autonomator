package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type daemonSocket struct {
	load      func() error
	judge     func(note bool) (*runstatus.Status, error)
	latest    func() (*runstatus.Status, <-chan struct{})
	ready     <-chan struct{}
	changed   func()
	gatherAll func(ctx context.Context)
	apply     func(c StateChange) error
	answerOf  func(ctx context.Context, q question) (any, error)
	run       func(ctx context.Context, q RunAsked, log io.Writer) (*RunResult, error)
	stop      func(ctx context.Context, name string) (Stopped, error)
	catchUp   func(name string) error
	startedAt time.Time

	requestPermission func(ctx context.Context, name string) (PermissionRequestFacts, error)
}

func (d *daemonSocket) listen(ctx context.Context, path string) error {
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

func (d *daemonSocket) serve(ctx context.Context, c net.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	context.AfterFunc(ctx, func() { _ = c.Close() })
	conn := serve.NewConn(c, c, serve.MaxRequest)
	hello := &serve.Hello{App: product.Name, BundleID: product.BundleID(), Version: product.Version, Protocol: serve.Protocol,
		StartedAt: d.startedAt, SchedulerAlive: true}
	if conn.Send(remote.Message{Type: "hello", Hello: hello}) != nil {
		return
	}
	go d.follow(ctx, conn)
	for {
		var req serve.Request
		if err := conn.Receive(&req); err != nil {
			return
		}
		if conn.Send(remote.Message{Type: "response", Response: d.answer(ctx, req, connLog{conn})}) != nil {
			return
		}
	}
}

func (d *daemonSocket) follow(ctx context.Context, conn *serve.Conn) {
	var sent *runstatus.Status
	for {
		s, changed := d.latest()
		if s != nil && s != sent {
			if conn.Send(remote.Message{Type: "status", Status: s}) != nil {
				return
			}
			sent = s
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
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
		out, err = d.judge(false)
	case req.Command == askChanged:
		if err = d.load(); err == nil {
			out, err = d.judge(true)
		}
		d.changed()
	case req.Command == askDoctor:
		d.gatherAll(ctx)
		out, err = d.judge(true)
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
	case req.Command == askCatchUp:
		name, _ := req.Args["name"].(string)
		err = d.catchUp(name)
	case req.Command == askPermission:
		name, _ := req.Args["name"].(string)
		out, err = d.requestPermission(ctx, name)
	default:
		err = errors.New("the scheduler doesn't answer " + req.Command)
	}
	if err == nil {
		res.Output, err = json.Marshal(out)
	}
	if err != nil {
		res.ExitCode, res.Error = 1, err.Error()
	}
	return res
}
