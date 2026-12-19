package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type daemonSocket struct {
	daemon    *daemon
	ready     chan struct{}
	once      sync.Once
	startedAt time.Time
}

func (s *daemonSocket) listen(ctx context.Context, at SocketPath) error {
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
			go s.serve(ctx, c)
		}
	}()
	return nil
}

func (s *daemonSocket) started() { s.once.Do(func() { close(s.ready) }) }

func (s *daemonSocket) serve(ctx context.Context, c net.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	context.AfterFunc(ctx, func() { _ = c.Close() })
	conn := serve.NewConn(c, c, serve.MaxRequest)
	hello := &serve.Hello{App: product.Name, BundleID: product.BundleID(), Version: product.Version, Protocol: serve.Protocol,
		StartedAt: s.startedAt}
	if conn.Send(remote.Message{Type: "hello", Hello: hello}) != nil {
		return
	}
	watching := false
	for {
		var req serve.Request
		if err := conn.Receive(&req); err != nil {
			return
		}
		res := s.answer(ctx, req, connLog{conn})
		if req.Command == askWatch && res.ExitCode == 0 && !watching {
			watching = true
			defer s.follow(ctx, conn, queryOf(req.Args))()
		}
		if conn.Send(remote.Message{Type: "response", Response: res}) != nil {
			return
		}
	}
}

func (s *daemonSocket) follow(ctx context.Context, conn *serve.Conn, v StatusQuery) (stop func()) {
	ctx, stop = context.WithCancel(ctx)
	go func() {
		_ = s.eachStatus(ctx, v, func(st *runstatus.Status) error { return conn.Send(remote.Message{Type: "status", Status: st}) })
	}()
	return stop
}

func (s *daemonSocket) eachStatus(ctx context.Context, v StatusQuery, each func(*runstatus.Status) error) error {
	select {
	case <-ctx.Done():
		return nil
	case <-s.ready:
	}
	var sent *runstatus.Status
	for {
		_, changed := s.daemon.judged.now()
		if st, err := s.daemon.judged.view(v, sent); err == nil && st != nil {
			if err := each(st); err != nil {
				return err
			}
			sent = st
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		}
	}
}

func (s *daemonSocket) statusLines(ctx context.Context, _ string, w io.Writer) error {
	events := streams.NewEmitter(w)
	var last []byte
	return s.eachStatus(ctx, StatusQuery{Detail: runstatus.DetailAll}.normal(), func(st *runstatus.Status) error {
		b, err := json.Marshal(st)
		if err != nil || bytes.Equal(b, last) {
			return err
		}
		last = b
		return events.Emit("status", st)
	})
}

func queryOf(args map[string]any) StatusQuery {
	var v StatusQuery
	if raw, err := json.Marshal(args); err == nil {
		_ = json.Unmarshal(raw, &v)
	}
	return v.normal()
}

func (s *daemonSocket) answer(ctx context.Context, req serve.Request, log io.Writer) *serve.Response {
	res := &serve.Response{ID: req.ID}
	var out any
	var err error
	select {
	case <-ctx.Done():
		err = ctx.Err()
	case <-s.ready:
	}
	d := s.daemon
	switch {
	case err != nil:
	case req.Command == askStatus:
		q := queryOf(req.Args)
		if q.Check {
			d.pl.runNowAndWait(ctx, d.live.top().gatheringHooks()...)
		}
		out, err = d.judged.view(q, nil)
	case req.Command == askWatch:
		_, err = d.judged.view(queryOf(req.Args), nil)
	case req.Command == askChanged:
		out, err = d.changed(ctx)
	case req.Command == askDaemon:
		var x any
		if x, err = requestOf(req.Args); err == nil {
			out, err = d.live.answer(ctx, x, log)
		}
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

func (d *daemon) act(ctx context.Context, x any, log io.Writer) (any, error) {
	if x, ok := x.(act); ok {
		return x.act(ctx, d, log)
	}
	return nil, fmt.Errorf("the daemon doesn't answer %s", kindOf(x))
}
