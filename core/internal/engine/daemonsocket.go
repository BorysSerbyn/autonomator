package engine

import (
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
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type daemonSocket struct {
	daemon    *daemon
	ready     chan struct{}
	once      sync.Once
	startedAt time.Time
	answering sync.WaitGroup
}

const answersWait = 5 * time.Second

func (s *daemonSocket) listen(ctx context.Context, at SocketPath) (stopListening func(), err error) {
	if err := at.prepare(); err != nil {
		return nil, err
	}
	path := at.Path
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	ctx, cancel := context.WithCancel(ctx)
	var once sync.Once
	closed := func() { once.Do(func() { _ = l.Close(); _ = os.Remove(path) }) }
	context.AfterFunc(ctx, closed)
	stopListening = func() {
		cancel()
		closed()
		answered := make(chan struct{})
		go func() { s.answering.Wait(); close(answered) }()
		select {
		case <-answered:
		case <-time.After(answersWait):
			logf("stopping with a command still being answered")
		}
	}
	s.answering.Go(func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s.answering.Go(func() { s.serve(ctx, c) })
		}
	})
	return stopListening, nil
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
		if (s.daemon.live.followables()[req.Command] != nil || req.Command == askJudgements) && res.ExitCode == 0 && !watching {
			watching = true
			s.answering.Go(func() { s.follow(ctx, conn, req) })
		}
		if remote.Respond(conn, res) != nil {
			return
		}
	}
}

func (s *daemonSocket) follow(ctx context.Context, conn *serve.Conn, req serve.Request) {
	g := s.daemon.live
	if what := g.followables()[req.Command]; what != nil {
		_ = what.follow(ctx, req.Args, func(part any) error { return conn.Send(serve.Message[any, any]{Type: "status", Status: &part}) })
		return
	}
	_ = g.writer.eachChange(ctx, func() error { return conn.Send(remote.Message{Type: "ping"}) })
}

func (g *graph) followables() map[string]followable {
	return map[string]followable{askWatch: g.watching, askNotifications: g.notifications}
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
		q := argsOf[StatusQuery](req.Args)
		if q.Check && d.refused == nil && d.readNow(ctx) == nil {
			d.live.hasHeardAll()
		}
		out, err = d.live.watching.partNow(q)
	case req.Command == askWatch:
		_, err = d.live.watching.asked(req.Args)
	case req.Command == askJudgements:
	case d.refused != nil:
		err = d.refused
	case d.live.followables()[req.Command] != nil:
		_, err = d.live.followables()[req.Command].asked(req.Args)
	case req.Command == askDaemon:
		var x any
		if x, err = requestOf(req.Args); err == nil {
			out, err = d.answer(ctx, x, log)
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

func (d *daemon) answer(ctx context.Context, x any, log io.Writer) (any, error) {
	if q, reads := x.(question); reads {
		return q.answer(ctx, d.live)
	}
	if err := d.live.disp.OnceBuilt(ctx); err != nil {
		return nil, err
	}
	switch x := x.(type) {
	case Mutation:
		return x, d.live.writer.applyAndAwait(ctx, x)
	case act:
		return x.act(ctx, d, log)
	}
	return nil, fmt.Errorf("the daemon doesn't answer %s", kindOf(x))
}
