package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNotes(t *testing.T) {
	var down atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch {
		case down.Load():
			w.WriteHeader(http.StatusBadGateway)
		case r.URL.Path == "/repos/o/public/releases/tags/v1.2.0" && auth == "":
			_, _ = w.Write([]byte(`{"tag_name":"v1.2.0","body":"## What's new\n- faster\n","html_url":"https://example.com/v1.2.0","published_at":"2026-11-23T10:00:00Z"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	ctx := context.Background()

	public := Source{Web: "http://127.0.0.1:1", API: api.URL, Repo: "o/public", Token: "leaked"}
	n, err := public.Notes(ctx, "v1.2.0")
	if err != nil || n.Body != "## What's new\n- faster" || n.URL != "https://example.com/v1.2.0" || n.PublishedAt == nil {
		t.Fatalf("public: %+v, %v", n, err)
	}
	if _, err := public.Notes(ctx, "v9.0.0"); err == nil || !strings.Contains(err.Error(), "no release v9.0.0") {
		t.Fatalf("missing: %v", err)
	}
	down.Store(true)
	if _, err := public.Notes(ctx, "v1.2.0"); err == nil {
		t.Fatal("GitHub down: no error")
	}
}
