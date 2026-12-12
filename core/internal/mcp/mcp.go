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

var ErrNeedsReauth = errors.New("needs re-authentication")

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

func (e *NeedsReauthError) Is(target error) bool { return target == ErrNeedsReauth }

func (e *NeedsReauthError) Unwrap() error { return e.Cause }

type Session = sdk.ClientSession

type TokenStore interface {
	Load(server string) (v string, ok bool, err error)
	Save(server, v string) error
	Forget(server string) error
}

type Client struct {
	Name, Version string
	Tokens        TokenStore
	LockDir       string
}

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
		clearRejected(c.Tokens, name)
	}
	return s, err
}

func (c *Client) Serve(ctx context.Context, name string, srv *sdk.Server) (*Session, error) {
	clientT, serverT := sdk.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, serverT, nil); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	return c.connect(ctx, name, clientT)
}

func command(spec pluginapi.ServerSpec) *exec.Cmd {
	cmd := exec.Command(spec.Command, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = os.Environ()
	for k, v := range spec.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	return cmd
}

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

var ConnectTimeout = 90 * time.Second

var errNoAnswer = errors.New("no answer")

func (c *Client) connect(ctx context.Context, name string, transport sdk.Transport) (*Session, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: c.Name, Version: c.Version}, nil)
	cctx, cancel := context.WithCancelCause(ctx)
	timer := time.AfterFunc(ConnectTimeout, func() { cancel(errNoAnswer) })
	session, err := client.Connect(cctx, transport, nil)
	if !timer.Stop() && err == nil && errors.Is(context.Cause(cctx), errNoAnswer) {
		_ = session.Close()
		err = cctx.Err()
	}
	if err != nil {
		cancel(nil)
		var nr *NeedsReauthError
		if errors.As(err, &nr) {
			return nil, nr
		}
		if errors.Is(context.Cause(cctx), errNoAnswer) && ctx.Err() == nil {
			return nil, fmt.Errorf("connect %s: %w after %s", name, errNoAnswer, ConnectTimeout)
		}
		return nil, fmt.Errorf("connect %s: %w", name, err)
	}
	return session, nil
}

type Tool struct {
	Name        string `json:"name" desc:"Name is the tool's; in a routine's allowlist, the allowlist's (the tool's, or server/tool)."`
	Server      string `json:"server,omitempty" desc:"Server is the plugin offering it, where more than one could."`
	ModelName   string `json:"modelName,omitempty" desc:"ModelName is the name the model calls it by, when it isn't Name\n(server__tool for server/tool)."`
	Description string `json:"description,omitempty"`
	InputSchema any    `json:"inputSchema,omitempty"`
	ReadOnly    *bool  `json:"readOnly,omitempty" desc:"ReadOnly is its readOnlyHint annotation, absent when it declares none:\nonly a read-only tool runs in a dry run; the others are writes\n(intercepted)."`
}

func ToolOf(t *sdk.Tool) Tool {
	out := Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema}
	if t.Annotations != nil {
		ro := t.Annotations.ReadOnlyHint
		out.ReadOnly = &ro
	}
	return out
}

func (t Tool) Reads() bool { return t.ReadOnly != nil && *t.ReadOnly }
