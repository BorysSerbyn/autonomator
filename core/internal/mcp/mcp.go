// Package mcp is the MCP client: it connects to local, remote and
// in-process servers, specs resolved, and signs in to remote ones with OAuth.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
)

// ErrNeedsReauth means a server's credentials are missing, expired or revoked and
// the user must sign in again (`autono auth login <server>`). Unattended runs
// report this as the "needs-reauth" outcome rather than a generic failure.
var ErrNeedsReauth = errors.New("needs re-authentication")

// NeedsReauthError names the server that needs re-authentication.
type NeedsReauthError struct {
	Server string
	Cause  error
}

func (e *NeedsReauthError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: needs re-authentication (run `"+product.Command+" auth login %s`): %v", e.Server, e.Server, e.Cause)
	}
	return fmt.Sprintf("%s: needs re-authentication (run `"+product.Command+" auth login %s`)", e.Server, e.Server)
}

// Is makes errors.Is(err, ErrNeedsReauth) work.
func (e *NeedsReauthError) Is(target error) bool { return target == ErrNeedsReauth }

// Unwrap returns the cause.
func (e *NeedsReauthError) Unwrap() error { return e.Cause }

// Session is an open connection to one MCP server.
type Session = sdk.ClientSession

// TokenStore keeps each remote server's OAuth sign-in.
type TokenStore interface {
	// Load is the server's sign-in; ok is false when none is kept.
	Load(server string) (v string, ok bool, err error)
	Save(server, v string) error
	Forget(server string) error
}

// Client opens sessions to servers.
type Client struct {
	// Name and Version are reported to servers as the client's.
	Name, Version string
	Tokens        TokenStore
	// LockDir holds the locks serializing OAuth refreshes; "" for none.
	LockDir string
}

// Connect opens a session to the server name, without user interaction
// (sign in to a remote one with Login first); spec's Auth is oauth for an
// OAuth sign-in, never left to its default.
func (c *Client) Connect(ctx context.Context, name string, spec pluginapi.ServerSpec) (*Session, error) {
	if spec.URL == "" {
		return c.connect(ctx, name, &sdk.CommandTransport{Command: command(spec)})
	}
	var handler auth.OAuthHandler
	if spec.Auth == pluginapi.AuthOAuth {
		h, err := c.unattendedAuth(name, spec)
		if err != nil {
			return nil, err
		}
		handler = h
	}
	s, err := c.connect(ctx, name, remoteTransport(spec, handler))
	if err == nil && handler != nil {
		clearRejected(c.Tokens, name) // the server took it after all
	}
	return s, err
}

// Serve opens a session to srv, an in-process server.
func (c *Client) Serve(ctx context.Context, name string, srv *sdk.Server) (*Session, error) {
	clientT, serverT := sdk.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, serverT, nil); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	return c.connect(ctx, name, clientT)
}

// command is a local server's command: spec's environment added to ours.
func command(spec pluginapi.ServerSpec) *exec.Cmd {
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = os.Environ()
	for k, v := range spec.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	return cmd
}

// remoteTransport builds the transport for a remote server: streamable HTTP or
// SSE, sending the spec's headers with every request.
func remoteTransport(srv pluginapi.ServerSpec, handler auth.OAuthHandler) sdk.Transport {
	headers := http.Header{}
	for k, v := range srv.Headers {
		headers.Set(k, v)
	}
	client := &http.Client{Transport: headerTransport{headers: headers, next: http.DefaultTransport}}
	if srv.Transport == pluginapi.TransportSSE {
		return &sdk.SSEClientTransport{Endpoint: srv.URL, HTTPClient: client}
	}
	return &sdk.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: client, OAuthHandler: handler, DisableStandaloneSSE: true}
}

// headerTransport adds fixed headers to every request.
type headerTransport struct {
	headers http.Header
	next    http.RoundTripper
}

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if len(t.headers) > 0 {
		req = req.Clone(req.Context())
		for k, vs := range t.headers {
			req.Header[k] = vs
		}
	}
	return t.next.RoundTrip(req)
}

// ConnectTimeout bounds connecting to a server (starting it and the MCP
// handshake), so one that never answers fails what needed it instead of
// hanging it. A first npx/uvx run, downloading the server, takes longest.
var ConnectTimeout = 90 * time.Second

// errNoAnswer is why a connect was given up on (ConnectTimeout).
var errNoAnswer = errors.New("no answer")

func (c *Client) connect(ctx context.Context, name string, transport sdk.Transport) (*Session, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: c.Name, Version: c.Version}, nil)
	// The deadline is a timer stopped once connected, not a context that
	// ends: a transport may keep the context for the session's life (SSE's
	// stream).
	cctx, cancel := context.WithCancelCause(ctx)
	timer := time.AfterFunc(ConnectTimeout, func() { cancel(errNoAnswer) })
	session, err := client.Connect(cctx, transport, nil)
	if !timer.Stop() && err == nil && errors.Is(context.Cause(cctx), errNoAnswer) {
		_ = session.Close() // connected just as it was given up on
		err = cctx.Err()
	}
	if err != nil {
		cancel(nil)
		var nr *NeedsReauthError
		if errors.As(err, &nr) {
			return nil, nr // drop transport wrapping; the reauth message is what matters
		}
		if errors.Is(context.Cause(cctx), errNoAnswer) && ctx.Err() == nil {
			return nil, fmt.Errorf("connect %s: %w after %s", name, errNoAnswer, ConnectTimeout)
		}
		return nil, fmt.Errorf("connect %s: %w", name, err)
	}
	return session, nil
}
