package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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
		<-s.ready
		var sent *runstatus.Status
		var last []byte
		for {
			_, changed := s.daemon.judged.now()
			s, err := s.daemon.judged.view(v, sent)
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
			d.pl.runNowAndWait(ctx, d.gatherers...)
		}
		out, err = d.judged.view(q, nil)
	case req.Command == askWatch:
		_, err = d.judged.view(queryOf(req.Args), nil)
	case req.Command == askChanged:
		out, err = d.changed(ctx)
	case req.Command == askApply:
		var c StateChange
		if c, err = changeOf(req.Args); err == nil {
			err = d.live.apply(c)
		}
	case req.Command == askQuestion:
		var q question
		if q, err = questionOf(req.Args); err == nil {
			out, err = q.answer(ctx, d.live)
		}
	case req.Command == askAct:
		var x act
		if x, err = actOf(req.Args); err == nil {
			out, err = x.act(ctx, d)
		}
	case req.Command == askRun:
		var q RunAsked
		var raw []byte
		if raw, err = json.Marshal(req.Args["run"]); err == nil {
			if err = json.Unmarshal(raw, &q); err == nil {
				out, err = d.pl.runAsked(ctx, q, log)
			}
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
