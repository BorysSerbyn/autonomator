package engine

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/filelock"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

type Client struct {
	daemon  serve.Transport
	running func() bool
}

func NewClient(l Layout) *Client {
	return &Client{daemon: l.DaemonSocket(), running: func() bool { return filelock.Held(l.DaemonLock()) }}
}

type CommandsOwn struct {
	*Client
	Layout  Layout
	secrets secrets.Store
}

func NewCommandsOwn(l Layout, store secrets.Store) *CommandsOwn {
	return &CommandsOwn{NewClient(l), l, store}
}

func (c *Client) request(ctx context.Context, x any, log io.Writer) (json.RawMessage, error) {
	return c.askFor(ctx, askDaemon, saidAs(x), log)
}

func saidAs(x any) map[string]any { return map[string]any{"kind": kindOf(x), "fields": x} }

func requested[T any](ctx context.Context, c *Client, x any, log io.Writer) (T, error) {
	var v T
	raw, err := c.request(ctx, x, log)
	if err != nil {
		return v, err
	}
	return v, json.Unmarshal(raw, &v)
}

var answerWait = 10 * time.Second

func answered[T any](c *Client, x any) (T, error) {
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	return requested[T](ctx, c, x, io.Discard)
}

func (c *Client) asks(x any) error {
	_, err := requested[any](context.Background(), c, x, io.Discard)
	return err
}

func asApplied[M Mutation](c *Client, m M) (M, error) {
	out, err := requested[M](context.Background(), c, m, io.Discard)
	if err != nil || reflect.ValueOf(out).IsNil() {
		return m, err
	}
	return out, nil
}

func (c *Client) tells(x any) (told func()) {
	conn, err := c.daemon.Dial()
	if err != nil {
		return func() {}
	}
	_ = serve.NewConn(conn, conn, serve.MaxMessage).Send(serve.Request{ID: 1, Command: askDaemon, Args: saidAs(x)})
	return func() { _ = conn.Close() }
}

type checkAct struct{ Things []string }

func (c *Client) asksToCheck(things ...statustree.Node) {
	x := &checkAct{}
	for _, n := range things {
		x.Things = append(x.Things, n.Key())
	}
	_, _ = answered[any](c, x)
}
