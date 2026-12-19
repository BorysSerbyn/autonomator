package mcp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type Endpoint struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

const ReadOnlyPath = "/read-only"

const servedPath = "/mcp"

const sessionTimeout = 24 * time.Hour

var ErrNeverServed = errors.New("the " + product.Command + " daemon has never served MCP")

func ReadEndpoint(path string) (Endpoint, error) {
	var e Endpoint
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return e, ErrNeverServed
	}
	if err != nil {
		return e, err
	}
	if err := json.Unmarshal(b, &e); err != nil {
		return e, fmt.Errorf("%s: %w", path, err)
	}
	if e.URL == "" || e.Token == "" {
		return Endpoint{}, fmt.Errorf("%s has no url or no token", path)
	}
	return e, nil
}

func (e Endpoint) Save(path string) error { return atomicfile.WriteJSON(path, e) }

func (e Endpoint) Authorization() string { return "Bearer " + e.Token }

func (e Endpoint) HTTPClient() *http.Client {
	return &http.Client{Transport: headerTransport{headers: http.Header{"Authorization": {e.Authorization()}}, next: http.DefaultTransport}}
}

func (c *Client) ConnectEndpoint(ctx context.Context, e Endpoint, path string) (*Session, error) {
	return c.connect(ctx, product.Command, &sdk.StreamableClientTransport{Endpoint: e.URL + path, HTTPClient: e.HTTPClient()})
}

type Listener struct {
	Endpoint
	ln      net.Listener
	server  *http.Server
	servers []*sdk.Server
	posts   atomic.Int64
}

func Listen(savedURL string, servers map[string]*sdk.Server) (*Listener, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(b)
	ln, err := listenLoopback(savedURL)
	if err != nil {
		return nil, err
	}
	l := &Listener{Endpoint: Endpoint{URL: "http://" + ln.Addr().String() + servedPath, Token: token}, ln: ln}
	mux := http.NewServeMux()
	for path, srv := range servers {
		l.servers = append(l.servers, srv)
		mux.Handle(servedPath+path, sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, &sdk.StreamableHTTPOptions{SessionTimeout: sessionTimeout}))
	}
	want := []byte(l.Authorization())
	l.server = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			l.posts.Add(1)
			defer l.posts.Add(-1)
		}
		mux.ServeHTTP(w, r)
	})}
	go func() { _ = l.server.Serve(ln) }()
	return l, nil
}

func listenLoopback(saved string) (net.Listener, error) {
	if u, err := url.Parse(saved); err == nil && u.Port() != "" {
		if ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", u.Port())); err == nil {
			return ln, nil
		}
	}
	return net.Listen("tcp", "127.0.0.1:0")
}

func (l *Listener) Close(answering time.Duration) {
	_ = l.ln.Close()
	l.server.SetKeepAlivesEnabled(false)
	for deadline := time.Now().Add(answering); l.posts.Load() > 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	go func() {
		for _, srv := range l.servers {
			for ss := range srv.Sessions() {
				_ = ss.Close()
			}
		}
	}()
	_ = l.server.Close()
}
