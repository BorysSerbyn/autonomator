package pings

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const (
	Ping   = "ping"
	Failed = "failed"
	Fail   = "fail"
	path   = "/ping/"
)

var Stream = streams.Stream{Name: "pings", Mode: streams.ModeLive, Events: streams.Events{
	{Type: Ping, Label: "a ping"},
	{Type: Failed, Label: "a ping saying it failed"},
}}

func NewID() string { return strings.ToLower(rand.Text()) }

func PortOf(user string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(user))
	return 20000 + int(h.Sum32()%10000)
}

func URL(port int, id string) string {
	return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + path + id
}

type event struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	To   string `json:"to"`
}

func Serve(ctx context.Context, port int, route func(id string) (hook string, ok bool), w io.Writer, log func(format string, args ...any)) error {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return streams.NeverStarted(err)
	}
	var mu sync.Mutex
	out := json.NewEncoder(w)
	started, n := time.Now().UnixNano(), 0
	tell := func(typ, hook string) error {
		mu.Lock()
		defer mu.Unlock()
		n++
		return out.Encode(event{ID: fmt.Sprintf("%d-%d", started, n), Type: typ, To: hook})
	}
	unknown := &unknownIDs{}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		id, ok := strings.CutPrefix(strings.TrimSuffix(r.URL.Path, "/"), path)
		switch {
		case !ok || id == "" || strings.Contains(id, "/"):
			http.NotFound(rw, r)
			return
		case r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodHead:
			rw.Header().Set("Allow", "GET, POST, HEAD")
			http.Error(rw, "ping with GET, POST or HEAD", http.StatusMethodNotAllowed)
			return
		}
		hook, known := route(id)
		if !known {
			unknown.note(r.RemoteAddr, log)
			http.NotFound(rw, r)
			return
		}
		typ := Ping
		if v, ok := r.URL.Query()[Fail]; ok && v[0] != "0" {
			typ = Failed
		}
		if err := tell(typ, hook); err != nil {
			http.Error(rw, "the app couldn't take it", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(rw, "OK\n")
	})}
	stopped := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stopped()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

type unknownIDs struct {
	mu     sync.Mutex
	logged time.Time
	since  int
}

func (u *unknownIDs) note(from string, log func(format string, args ...any)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.since++
	if now := time.Now(); now.Sub(u.logged) >= time.Minute {
		if u.since == 1 {
			log("pings: a ping for an ID no automation listening has, from %s", from)
		} else {
			log("pings: %d pings for IDs no automation listening has since the last line about them, the last from %s", u.since, from)
		}
		u.logged, u.since = now, 0
	}
}
