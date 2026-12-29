//go:build unix

package engine

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type servingBackend struct{ modelBackend }

func (*servingBackend) Served(context.Context) llm.Served { return llm.Served{} }

func TestARunOnAProviderThatIsBrokenDoesntStart(t *testing.T) {
	a := testApp(t)
	m := &fakeModel{gate: make(chan struct{}), started: make(chan struct{}, 1)}
	close(m.gate)
	t.Cleanup(registry.ReplaceAPIsForTests(func(name string, to api.Connection, e llm.Env) llm.Backend {
		return &servingBackend{modelBackend{api.New(name, to, e), m}}
	}))
	var is atomic.Pointer[llm.Served]
	is.Store(&llm.Served{})
	was := whatItServes
	whatItServes = func(context.Context, llm.ServesModels) llm.Served { return *is.Load() }
	t.Cleanup(func() { whatItServes = was })
	addStream(t, a, "inbox", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: inbox}\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo. {{> memories}}\n", "")
	p := listen(t, a)
	on := a.graph.provider(testProvider)
	read := func(now llm.Served) {
		t.Helper()
		is.Store(&now)
		worked(t, a.graph.run(t.Context(), on.asker))
	}
	comes := func(id string) *runstatus.Run {
		t.Helper()
		p.prints("inbox", []occurrence.Observed{{ID: id, Type: "email.received", At: time.Now(), Stream: "inbox"}})
		p.disp.Wait()
		return a.graph.automation("triage").lastRun()
	}
	down, without := llm.Served{Problem: "nothing answers at it", Unreachable: true}, llm.Served{Listed: true, Models: []string{"other"}}
	for want, broken := range map[string]llm.Served{"nothing answers": down, "doesn't have the model small": without} {
		read(broken)
		if run := comes(want); len(m.jobs) != 0 || run == nil || run.Outcome != runstatus.OutcomeFailed || run.StoppedBy != on.Key() || !strings.Contains(run.Reason, want) {
			t.Fatalf("%s: %d runs started, and it's recorded as %+v", want, len(m.jobs), run)
		}
	}
	read(down)
	is.Store(&llm.Served{Listed: true, Models: []string{"small"}})
	if run := comes("back"); len(m.jobs) != 1 || run.Outcome != runstatus.OutcomeSuccess {
		t.Fatalf("it answers again since it was last asked: %d runs started, and it's recorded as %+v", len(m.jobs), run)
	}
}
