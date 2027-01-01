package engine

import (
	"cmp"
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
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/remote"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/serve"
)

const (
	askStatus        = "status"
	askDaemon        = "ask"
	askWatch         = "watch"
	askEvaluators    = "evaluators"
	askLastChange    = "last change"
	askAtWork        = "automations at work"
	askNotifications = EndNotifications
	askAutomations   = EndAutomations
	askStreams       = EndStreams
	askUpdates       = EndUpdates
	askSetup         = EndSetup
	askRemotes       = EndRemotes
	askProviders     = EndProviders
)

var errDaemonDown error = &said.Error{Text: said.T("the daemon isn't running, or stopped responding: start it with `", said.Cmd("login-items", "start"), "`")}

var errDaemonBusy error = &said.Error{Text: said.T("the daemon is running but didn't answer in time: it may still be starting, so try again in a moment")}

var startingWait = 10 * time.Second

func (c *Client) whileStarting(ctx context.Context, dial func() error) error {
	until := time.Now().Add(startingWait)
	for {
		err := dial()
		if !errors.Is(err, serve.ErrUnreachable) || time.Now().After(until) || !c.running() {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (c *Client) stagingAllowed() error {
	if !c.running() {
		return errDaemonDown
	}
	return nil
}

func (c *Client) askFor(ctx context.Context, command string, args map[string]any, log io.Writer) (json.RawMessage, error) {
	var conn io.ReadWriteCloser
	err := c.whileStarting(ctx, func() (err error) {
		if conn, err = c.daemon.Dial(); err != nil {
			return serve.ErrUnreachable
		}
		return nil
	})
	if err != nil {
		return nil, errDaemonDown
	}
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	defer func() { _ = conn.Close() }()
	session := serve.NewConn(conn, conn, serve.MaxMessage)
	if err := session.Send(serve.Request{ID: 1, Command: command, Args: args}); err != nil {
		return nil, errDaemonDown
	}
	for {
		var m remote.Message
		if err := session.Receive(&m); err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, errDaemonBusy
			}
			return nil, cmp.Or(ctx.Err(), errDaemonDown)
		}
		switch {
		case m.Type == "log":
			_, _ = io.WriteString(log, m.Log)
		case m.Type == "response" && m.Response != nil:
			return m.Response.Output, m.Response.Err()
		}
	}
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
