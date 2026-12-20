package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

const handshakeLimit = 30 * time.Second

type Relay struct {
	Endpoint     string
	Path         string
	Down         string
	Instructions string
	client       sdk.Connection

	mu         sync.Mutex
	daemon     sdk.Connection
	init       *jsonrpc.Request
	initResult json.RawMessage
	pending    map[jsonrpc.ID]bool
	stale      bool
	retrying   bool
}

var handshakeID, _ = jsonrpc.MakeID(product.Command + "-relay")

func (r *Relay) Run(ctx context.Context, stdio sdk.Transport) error {
	r.pending = map[jsonrpc.ID]bool{}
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

func (r *Relay) initialize(ctx context.Context, req *jsonrpc.Request) {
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

func (r *Relay) forward(ctx context.Context, msg jsonrpc.Message) {
	req, isCall := msg.(*jsonrpc.Request)
	isCall = isCall && req.IsCall()
	for range 2 {
		conn, err := r.connection(ctx)
		if err != nil {
			break
		}
		if isCall {
			r.mu.Lock()
			r.pending[req.ID] = false
			r.mu.Unlock()
		}
		err = conn.Write(ctx, msg)
		if isCall {
			r.sent(ctx, conn, req.ID, err == nil)
		}
		if err == nil {
			return
		}
		r.lost(ctx, conn)
	}
	if isCall {
		r.alone(ctx, req)
	}
}

func (r *Relay) sent(ctx context.Context, conn sdk.Connection, id jsonrpc.ID, written bool) {
	r.mu.Lock()
	_, unanswered := r.pending[id]
	cut := unanswered && written && r.daemon != conn
	if unanswered && written && !cut {
		r.pending[id] = true
	} else {
		delete(r.pending, id)
	}
	r.mu.Unlock()
	if cut {
		r.callAgain(ctx, id)
	}
}

func (r *Relay) connection(ctx context.Context) (sdk.Connection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.daemon != nil {
		return r.daemon, nil
	}
	e, err := ReadEndpoint(r.Endpoint)
	if err != nil {
		return nil, err
	}
	conn, err := (&sdk.StreamableClientTransport{
		Endpoint: e.URL + r.Path, MaxRetries: -1,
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

func (r *Relay) handshake(ctx context.Context, conn sdk.Connection) error {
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

func (r *Relay) listen(ctx context.Context, conn sdk.Connection) {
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

func (r *Relay) lost(ctx context.Context, conn sdk.Connection) {
	r.mu.Lock()
	if r.daemon != conn {
		r.mu.Unlock()
		return
	}
	r.daemon, r.stale = nil, true
	var cut []jsonrpc.ID
	for id, written := range r.pending {
		if written {
			cut = append(cut, id)
			delete(r.pending, id)
		}
	}
	r.mu.Unlock()
	_ = conn.Close()
	for _, id := range cut {
		r.callAgain(ctx, id)
	}
	r.retry(ctx)
}

func (r *Relay) callAgain(ctx context.Context, id jsonrpc.ID) {
	_ = r.client.Write(ctx, &jsonrpc.Response{ID: id, Error: &jsonrpc.Error{Code: jsonrpc.CodeInternalError,
		Message: "The " + product.Command + " daemon stopped during this call (as it does to update): call again."}})
}

func (r *Relay) retry(ctx context.Context) {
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

func (r *Relay) alone(ctx context.Context, req *jsonrpc.Request) {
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
			Instructions:    r.Down + "\n\n" + r.Instructions,
		}
	case "ping":
		result = struct{}{}
	case "tools/list":
		result = &sdk.ListToolsResult{Tools: []*sdk.Tool{}}
	case "tools/call":
		result = &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: r.Down}}, IsError: true}
	default:
		_ = r.client.Write(ctx, &jsonrpc.Response{ID: req.ID, Error: &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: r.Down}})
		return
	}
	b, err := json.Marshal(result)
	if err != nil {
		return
	}
	_ = r.client.Write(ctx, &jsonrpc.Response{ID: req.ID, Result: b})
}
