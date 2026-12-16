package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type judgements struct {
	mu            sync.Mutex
	latest        *runstatus.Status
	err           error
	started, done int
	changed       chan struct{}
}

func newJudgements() *judgements { return &judgements{changed: make(chan struct{})} }

func (j *judgements) starting() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.started++
}

func (j *judgements) judged(s *runstatus.Status, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.done, j.err = j.started, err
	if s != nil {
		j.latest = s
	}
	j.announce()
}

func (j *judgements) heartbeat(validUntil time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.latest != nil {
		j.latest = j.latest.Until(validUntil)
		j.announce()
	}
}

func (j *judgements) announce() {
	close(j.changed)
	j.changed = make(chan struct{})
}

func (j *judgements) now() (*runstatus.Status, <-chan struct{}) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.latest, j.changed
}

func (j *judgements) after(ctx context.Context, pass func()) (*runstatus.Status, error) {
	j.mu.Lock()
	asked := j.started
	j.mu.Unlock()
	pass()
	return j.until(ctx, func() bool { return j.done > asked })
}

func (j *judgements) first(ctx context.Context) (*runstatus.Status, error) {
	return j.until(ctx, func() bool { return j.done > 0 })
}

func (j *judgements) until(ctx context.Context, judged func() bool) (*runstatus.Status, error) {
	for {
		j.mu.Lock()
		s, err, changed, ok := j.latest, j.err, j.changed, judged()
		j.mu.Unlock()
		switch {
		case ok && s != nil:
			return s, nil
		case ok:
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
	}
}

type daemonSocket struct {
	judgements      *judgements
	pass, gathering func()
	gatherAll       func(ctx context.Context)
	startedAt       time.Time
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
		if conn.Send(remote.Message{Type: "response", Response: d.answer(ctx, req)}) != nil {
			return
		}
	}
}

func (d *daemonSocket) follow(ctx context.Context, conn *serve.Conn) {
	var sent *runstatus.Status
	for {
		s, changed := d.judgements.now()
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

func (d *daemonSocket) answer(ctx context.Context, req serve.Request) *serve.Response {
	res := &serve.Response{ID: req.ID}
	var s *runstatus.Status
	var err error
	switch req.Command {
	case askStatus:
		s, err = d.judgements.first(ctx)
	case askChanged:
		s, err = d.judgements.after(ctx, d.gathering)
	case askDoctor:
		d.gatherAll(ctx)
		s, err = d.judgements.after(ctx, d.pass)
	default:
		err = errors.New("the scheduler doesn't answer " + req.Command)
	}
	if err == nil {
		res.Output, err = json.Marshal(s)
	}
	if err != nil {
		res.ExitCode, res.Error = 1, err.Error()
	}
	return res
}
