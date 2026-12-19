package mcp

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
)

type Endpoint struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

const ReadOnlyPath = "/read-only"

const servedPath = "/mcp"

const sessionTimeout = 24 * time.Hour

func ReadEndpoint(path string) (Endpoint, error) {
	var e Endpoint
	b, err := os.ReadFile(path)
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

func (e Endpoint) Save(path string) error {
	b, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, append(b, '\n'))
}

func (e Endpoint) Authorization() string { return "Bearer " + e.Token }

type Listener struct {
	Endpoint
	ln      net.Listener
	server  *http.Server
	servers []*sdk.Server
}

func Listen(saved Endpoint, servers map[string]*sdk.Server) (*Listener, error) {
	token := saved.Token
	if token == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		token = hex.EncodeToString(b)
	}
	ln, err := listenLoopback(saved.URL)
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

func (l *Listener) Close(drain func()) {
	_ = l.ln.Close()
	l.server.SetKeepAlivesEnabled(false)
	if drain != nil {
		drain()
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
