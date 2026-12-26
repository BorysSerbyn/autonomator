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
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestTheHealthCheckExampleFailsWhileAnEndpointIsDown(t *testing.T) {
	var failures atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/b" && failures.Add(-1) >= 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()

	example, dir := filepath.Join("..", "..", "..", "examples", "health-check"), t.TempDir()
	for _, file := range []string{automations.ProgramFile, "health-check"} {
		source := string(ok(os.ReadFile(filepath.Join(example, file)))(t))
		source = strings.NewReplacer("--retry-delay 10", "--retry-delay 1", "http://127.0.0.1:8080/healthz", server.URL+"/a", "http://127.0.0.1:8081/healthz", server.URL+"/b").Replace(source)
		if err := os.WriteFile(filepath.Join(dir, file), []byte(source), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	a := testApp(t)
	x := addPinged(t, a, "health-check", filepath.Join(dir, automations.ProgramFile), true)
	p := listen(t, a)
	for _, asked := range []struct {
		failures int32
		want     runstatus.Outcome
		reason   string
	}{
		{0, runstatus.OutcomeSuccess, "Every endpoint answers"},
		{1, runstatus.OutcomeSuccess, "Every endpoint answers"},
		{3, runstatus.OutcomeFailed, "Down: " + server.URL + "/b"},
		{0, runstatus.OutcomeSuccess, "Every endpoint answers"},
	} {
		failures.Store(asked.failures)
		occ := ok(a.RunNow(x, nil, time.Now()))(t)
		p.disp.Submit(context.Background(), dueOf(RunConfig{Trigger: occurrence.Trigger{Staleness: time.Hour}}, occ))
		p.disp.Wait()
		if run := lastRunOf(a, x.Name()); run == nil || run.Outcome != asked.want || !strings.HasSuffix(run.Reason, asked.reason) {
			t.Fatalf("after %d failures: %+v", asked.failures, run)
		}
	}
}
