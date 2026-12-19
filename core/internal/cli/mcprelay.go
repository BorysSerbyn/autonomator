package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func newMCPServeCmd() *cobra.Command {
	var readOnlyMode bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Relay an MCP client over stdio to the tools the daemon serves",
		Long: "For MCP clients that start a server over stdio (Claude Desktop, or one set up by hand): it passes the client's " +
			"messages to the daemon's MCP server, whose tools are the commands used most: reading status, " + edge.Tree + " and runs, " +
			"the guide, and adding, changing, running and deleting " + edge.Nouns + ". Everything else is the CLI. " +
			"While the daemon isn't running it answers on its own, saying so, and offers the tools once it runs. " +
			"--read-only relays only the read-only tools.",
		Example:     "  claude mcp add " + product.Command + " -- " + product.Command + " mcp serve",
		Annotations: readOnly(),
		Args:        cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := configPath(cmd)
			if err != nil {
				return err
			}
			r := &stdioRelay{endpoint: engine.LayoutOf(cfg).MCPEndpoint(), pending: map[jsonrpc.ID]bool{}}
			if readOnlyMode {
				r.path = mcp.ReadOnlyPath
			}
			err = r.run(cmd.Context(), &sdk.StdioTransport{})
			if cmd.Context().Err() != nil {
				return nil
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&readOnlyMode, "read-only", false, "relay only read-only tools")
	return cmd
}

var daemonDown = "The " + product.Command + " daemon isn't running, so its tools can't be used: start it with `" +
	product.Command + " login-items start`. Its tools appear once it runs."

const handshakeLimit = 30 * time.Second

type stdioRelay struct {
	endpoint string
	path     string
	client   sdk.Connection

	mu         sync.Mutex
	daemon     sdk.Connection
	init       *jsonrpc.Request
	initResult json.RawMessage
	pending    map[jsonrpc.ID]bool
	stale      bool
	retrying   bool
}

var handshakeID, _ = jsonrpc.MakeID(product.Command + "-relay")

func (r *stdioRelay) run(ctx context.Context, stdio sdk.Transport) error {
	client, err := stdio.Connect(ctx)
	if err != nil {
		return err
	}
	r.client = client
	defer func() {
		r.mu.Lock()
		if r.daemon != nil {
			_ = r.daemon.Close()
		}
		r.mu.Unlock()
	}()
	for {
		msg, err := client.Read(ctx)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		req, isReq := msg.(*jsonrpc.Request)
		switch {
		case isReq && req.Method == "initialize":
			r.initialize(ctx, req)
		case isReq && req.Method == "notifications/initialized":
		case isReq && req.IsCall():
			go r.forward(ctx, msg)
		default:
			r.forward(ctx, msg)
		}
	}
}

func (r *stdioRelay) initialize(ctx context.Context, req *jsonrpc.Request) {
	r.mu.Lock()
	r.init = req
	old := r.daemon
	r.daemon = nil
	r.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	if _, err := r.connection(ctx); err == nil {
		r.mu.Lock()
		result := r.initResult
		r.mu.Unlock()
		_ = r.client.Write(ctx, &jsonrpc.Response{ID: req.ID, Result: result})
		return
	}
	r.alone(ctx, req)
}

func (r *stdioRelay) forward(ctx context.Context, msg jsonrpc.Message) {
	req, isCall := msg.(*jsonrpc.Request)
	isCall = isCall && req.IsCall()
	for range 2 {
		conn, err := r.connection(ctx)
		if err != nil {
			break
		}
		if isCall {
			r.mu.Lock()
			r.pending[req.ID] = true
			r.mu.Unlock()
		}
		if err := conn.Write(ctx, msg); err == nil {
			return
		}
		if isCall {
			r.mu.Lock()
			delete(r.pending, req.ID)
			r.mu.Unlock()
		}
		r.lost(ctx, conn)
	}
	if isCall {
		r.alone(ctx, req)
	}
}

func (r *stdioRelay) connection(ctx context.Context) (sdk.Connection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.daemon != nil {
		return r.daemon, nil
	}
	e, err := mcp.ReadEndpoint(r.endpoint)
	if err != nil {
		return nil, err
	}
	conn, err := (&sdk.StreamableClientTransport{
		Endpoint: e.URL + r.path, MaxRetries: -1,
		HTTPClient: e.HTTPClient(),
	}).Connect(ctx)
	if err != nil {
		return nil, err
	}
	if err := r.handshake(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	r.daemon = conn
	go r.listen(ctx, conn)
	if r.stale {
		r.stale = false
		_ = r.client.Write(ctx, &jsonrpc.Request{Method: "notifications/tools/list_changed"})
	}
	return conn, nil
}

func (r *stdioRelay) handshake(ctx context.Context, conn sdk.Connection) error {
	ctx, cancel := context.WithTimeout(ctx, handshakeLimit)
	defer cancel()
	first := &jsonrpc.Request{ID: handshakeID, Method: "ping"}
	if r.init != nil {
		first = &jsonrpc.Request{ID: handshakeID, Method: r.init.Method, Params: r.init.Params}
	}
	if err := conn.Write(ctx, first); err != nil {
		return err
	}
	for {
		msg, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		res, ok := msg.(*jsonrpc.Response)
		if !ok || res.ID != handshakeID {
			continue
		}
		if res.Error != nil {
			return res.Error
		}
		if r.init == nil {
			return nil
		}
		r.initResult = res.Result
		return conn.Write(ctx, &jsonrpc.Request{Method: "notifications/initialized", Params: json.RawMessage("{}")})
	}
}

func (r *stdioRelay) listen(ctx context.Context, conn sdk.Connection) {
	for {
		msg, err := conn.Read(ctx)
		if err != nil {
			r.lost(ctx, conn)
			return
		}
		if res, ok := msg.(*jsonrpc.Response); ok {
			r.mu.Lock()
			delete(r.pending, res.ID)
			r.mu.Unlock()
		}
		_ = r.client.Write(ctx, msg)
	}
}

func (r *stdioRelay) lost(ctx context.Context, conn sdk.Connection) {
	r.mu.Lock()
	if r.daemon != conn {
		r.mu.Unlock()
		return
	}
	r.daemon, r.stale = nil, true
	pending := r.pending
	r.pending = map[jsonrpc.ID]bool{}
	r.mu.Unlock()
	_ = conn.Close()
	for id := range pending {
		_ = r.client.Write(ctx, &jsonrpc.Response{ID: id, Error: &jsonrpc.Error{Code: jsonrpc.CodeInternalError,
			Message: "The " + product.Command + " daemon stopped during this call (as it does to update): call again."}})
	}
	r.retry(ctx)
}

func (r *stdioRelay) retry(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retrying {
		return
	}
	r.retrying = true
	go func() {
		for wait := 250 * time.Millisecond; ; wait = min(2*wait, 10*time.Second) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if _, err := r.connection(ctx); err == nil {
				r.mu.Lock()
				r.retrying = false
				r.mu.Unlock()
				return
			}
		}
	}()
}

func (r *stdioRelay) alone(ctx context.Context, req *jsonrpc.Request) {
	r.mu.Lock()
	r.stale = true
	r.mu.Unlock()
	r.retry(ctx)
	var result any
	switch req.Method {
	case "initialize":
		var params sdk.InitializeParams
		_ = json.Unmarshal(req.Params, &params)
		result = &sdk.InitializeResult{
			ProtocolVersion: params.ProtocolVersion,
			Capabilities:    &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{ListChanged: true}},
			ServerInfo:      &sdk.Implementation{Name: product.Command, Version: product.Version},
			Instructions:    daemonDown,
		}
	case "ping":
		result = struct{}{}
	case "tools/list":
		result = &sdk.ListToolsResult{Tools: []*sdk.Tool{}}
	case "tools/call":
		result = toolText(daemonDown, true)
	default:
		_ = r.client.Write(ctx, &jsonrpc.Response{ID: req.ID, Error: &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: daemonDown}})
		return
	}
	b, err := json.Marshal(result)
	if err != nil {
		return
	}
	_ = r.client.Write(ctx, &jsonrpc.Response{ID: req.ID, Result: b})
}
