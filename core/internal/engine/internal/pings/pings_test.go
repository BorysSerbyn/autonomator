package pings

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestAPingIsAnEventForTheAutomationItsIDBelongsTo(t *testing.T) {
	port, id := freePort(t), NewID()
	r, w := io.Pipe()
	var mu sync.Mutex
	var logged []string
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- Serve(ctx, port, func(got string) (string, bool) { return "backup-check", got == id }, w, func(format string, args ...any) {
			mu.Lock()
			logged = append(logged, fmt.Sprintf(format, args...))
			mu.Unlock()
		})
	}()
	lines := bufio.NewScanner(r)
	get := func(method, url string) int {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			req, _ := http.NewRequest(method, url, nil)
			resp, err := http.DefaultClient.Do(req)
			if err == nil {
				_ = resp.Body.Close()
				return resp.StatusCode
			}
			if time.Now().After(deadline) {
				t.Fatal(err)
			}
		}
	}
	heard := func() string {
		t.Helper()
		if !lines.Scan() {
			t.Fatal("no line")
		}
		ev, _, err := streams.ParseLine(lines.Bytes(), time.Now())
		if err != nil || ev == nil {
			t.Fatalf("%s: %v", lines.Text(), err)
		}
		return ev.Type + " to " + ev.To
	}

	for _, c := range []struct{ method, query, want string }{
		{http.MethodGet, "", "ping to backup-check"},
		{http.MethodPost, "?fail", "failed to backup-check"},
		{http.MethodGet, "?fail=1", "failed to backup-check"},
		{http.MethodHead, "?fail=0", "ping to backup-check"},
	} {
		go func() { get(c.method, URL(port, id)+c.query) }()
		if got := heard(); got != c.want {
			t.Fatalf("%s %s: %s, want %s", c.method, c.query, got, c.want)
		}
	}
	for range 3 {
		if code := get(http.MethodGet, URL(port, "nobodys")); code != http.StatusNotFound {
			t.Fatalf("an unknown ID: %d", code)
		}
	}
	if code := get(http.MethodDelete, URL(port, id)); code != http.StatusMethodNotAllowed {
		t.Fatalf("a DELETE: %d", code)
	}
	mu.Lock()
	if len(logged) != 1 || !strings.Contains(logged[0], "no automation listening has") || strings.Contains(logged[0], "nobodys") {
		t.Fatalf("logged %q", logged)
	}
	mu.Unlock()
	cancel()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}
