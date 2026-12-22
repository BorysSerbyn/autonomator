//go:build unix

package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

func TestTheHealthCheckExampleRunsOnlyWhenTheEndpointsChange(t *testing.T) {
	var broken atomic.Value
	broken.Store("")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(broken.Load().(string), r.URL.Path) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()

	a := testApp(t)
	example := filepath.Join("..", "..", "..", "examples", "health-check")
	script := ok(os.ReadFile(filepath.Join(example, "poll-endpoints")))(t)
	source := string(ok(os.ReadFile(filepath.Join(example, streams.File)))(t))
	source = strings.NewReplacer("./poll-endpoints", "./watch", "http://127.0.0.1:8080/healthz", server.URL+"/a?x=1&y=2", "http://127.0.0.1:8081/healthz", server.URL+"/b").Replace(source)
	addStream(t, a, "endpoints", source, strings.TrimPrefix(string(script), "#!/bin/sh\n"))
	addPinged(t, a, "health-check", filepath.Join(example, automations.ProgramFile), true)

	for _, polled := range []struct {
		broken string
		runs   int
		last   runstatus.Outcome
		reason string
	}{
		{"", 0, "", ""},
		{"/a", 0, "", ""},
		{"", 0, "", ""},
		{"/a /b", 0, "", ""},
		{"/a /b", 1, runstatus.OutcomeFailed, "Down: " + server.URL + "/a?x=1&y=2, " + server.URL + "/b"},
		{"/a /b", 1, runstatus.OutcomeFailed, ""},
		{"/a", 2, runstatus.OutcomeFailed, "Down: " + server.URL + "/a?x=1&y=2"},
		{"/b", 2, runstatus.OutcomeFailed, ""},
		{"", 3, runstatus.OutcomeSuccess, ""},
		{"/a", 3, runstatus.OutcomeSuccess, ""},
		{"/a", 4, runstatus.OutcomeFailed, ""},
	} {
		broken.Store(polled.broken)
		a.graph.changeStreamRead("endpoints", func(st *streams.StreamState) { st.LastPollAt = nil })
		ctx, cancel := context.WithCancel(context.Background())
		p := newPipeline(context.Background(), a)
		p.sync(ctx, a, daemonPass(t, a))
		waitUntil(t, "the poll", func() bool { return a.graph.streamRead("endpoints").LastPollAt != nil })
		waitUntil(t, "its run", func() bool {
			runs, _ := history.List(a.Layout.History(), history.Filter{Hook: "health-check"})
			last := lastRunOf(a, "health-check")
			return len(runs) == polled.runs && (last == nil || last.Outcome == polled.last)
		})
		cancel()
		p.stop()
		if last := lastRunOf(a, "health-check"); last != nil && !strings.HasSuffix(last.Reason, polled.reason) {
			t.Fatalf("with %q broken: %+v", polled.broken, last)
		}
	}
}
