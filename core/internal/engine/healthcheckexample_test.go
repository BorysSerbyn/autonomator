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
	status := http.StatusServiceUnavailable
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/b" && failures.Add(-1) >= 0 {
			w.WriteHeader(status)
		}
	}))
	defer server.Close()

	example, dir := filepath.Join("..", "..", "..", "examples", "health-check"), t.TempDir()
	for file, changes := range map[string][]string{
		automations.ProgramFile: {"http://127.0.0.1:8080/healthz", server.URL + "/a", "http://127.0.0.1:8081/healthz", server.URL + "/b"},
		"health-check":          {"--retry-delay 10", "--retry-delay 1"},
	} {
		source := string(ok(os.ReadFile(filepath.Join(example, file)))(t))
		for i := 0; i < len(changes); i += 2 {
			if !strings.Contains(source, changes[i]) {
				t.Fatalf("%s no longer says %q", file, changes[i])
			}
			source = strings.ReplaceAll(source, changes[i], changes[i+1])
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(source), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	a := testApp(t)
	if _, err := ownOf(a).Add(context.Background(), Hooks, "health-check", filepath.Join(dir, automations.ProgramFile), false); err != nil {
		t.Fatal(err)
	}
	if err := a.TrustNow("health-check"); err != nil {
		t.Fatal(err)
	}
	x := ok(a.InstalledAutomation("health-check"))(t)
	p := listen(t, a)
	for _, asked := range []struct {
		failures int32
		status   int
		want     runstatus.Outcome
		reason   string
	}{
		{1, http.StatusServiceUnavailable, runstatus.OutcomeSuccess, "Every endpoint answers"},
		{3, http.StatusServiceUnavailable, runstatus.OutcomeFailed, "Down: " + server.URL + "/b"},
		{1, http.StatusFound, runstatus.OutcomeFailed, "Down: " + server.URL + "/b"},
	} {
		status = asked.status
		failures.Store(asked.failures)
		occ := ok(a.RunNow(x, nil, time.Now()))(t)
		p.disp.Submit(context.Background(), dueOf(RunConfig{Trigger: occurrence.Trigger{Staleness: time.Hour}}, occ))
		p.disp.Wait()
		if run := lastRunOf(a, x.Name()); run == nil || run.Outcome != asked.want || !strings.HasSuffix(run.Reason, asked.reason) {
			t.Fatalf("after %d of %d: %+v", asked.failures, asked.status, run)
		}
	}
}
