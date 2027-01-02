//go:build unix

package engine

import (
	"context"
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

func (*servingBackend) Served(context.Context, ...string) llm.Served { return llm.Served{} }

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
	whatItServes = func(context.Context, llm.ServesModels, ...string) llm.Served { return *is.Load() }
	t.Cleanup(func() { whatItServes = was })
	addStream(t, a, "inbox", "executable: ./watch\nmode: live\n", "true\n")
	addOnEvents(t, a, "triage", "triage.prompt", "---\nautonomator.on: {stream: inbox}\nautonomator.outcome: {done: It is done, nothingToDo: []}\n---\nGo. {{> memories}}\n", "")
	p := listen(t, a)
	on := a.graph.provider(testProvider)
	read := func(now llm.Served) {
		t.Helper()
		is.Store(&now)
		worked(t, a.graph.says(t.Context(), theModels.to(on)))
	}
	comes := func(id string) *runstatus.Run {
		t.Helper()
		p.prints("inbox", []occurrence.Observed{{ID: id, Type: "email.received", At: time.Now(), Stream: "inbox"}})
		p.a.graph.Going.Wait()
		return a.graph.automation("triage").lastRun()
	}
	down := llm.Served{Problem: "nothing answers at it", Unreachable: true}
	read(down)
	if run := comes("down"); len(m.jobs) != 0 || run == nil || run.Outcome != runstatus.OutcomeQueued || len(a.graph.automation("triage").waits()) != 1 {
		t.Fatalf("nothing answers: %d runs started, and it's recorded as %+v", len(m.jobs), run)
	}
	has := func(name string, on int) llm.ServedModel {
		return llm.ServedModel{ID: name, Released: time.Unix(int64(on), 0)}
	}
	is.Store(&llm.Served{Listed: true, Models: []llm.ServedModel{has("acme-small-2", 2), has("acme-small-3", 3), has("acme-large-4", 4)}})
	if run := comes("back"); len(m.jobs) != 0 || run == nil || run.Outcome != runstatus.OutcomeQueued {
		t.Fatalf("as it was last seen, nothing answers: %d runs started, and it's recorded as %+v", len(m.jobs), run)
	}
	read(*is.Load())
	p.a.graph.Going.Wait()
	if len(m.jobs) != 2 || m.jobs[0].Model != "acme-small-3" || !a.graph.automation("triage").waitsForNothing() {
		t.Fatalf("what came while nothing answered hasn't run: %d runs started", len(m.jobs))
	}
	lacks := map[string]llm.AskedByName{"small": {Lacks: true}}
	read(llm.Served{Listed: true, Models: []llm.ServedModel{has("acme-large-4", 4)}, Named: lacks})
	if run := comes("without"); len(m.jobs) != 2 || run.Outcome != runstatus.OutcomeQueued {
		t.Fatalf("it has no such model: %d runs started, and it's recorded as %+v", len(m.jobs), run)
	}
	shown := a.graph.shownAt(t, time.Now())
	if p := problemSaying(shown.Reaching(), "test doesn't have the model small"); p == nil || p.Node != a.graph.automation("triage").Key() {
		t.Fatalf("its automation doesn't say so: %+v", shown.Reaching())
	}
	read(llm.Served{Listed: true, Models: []llm.ServedModel{has("acme-small-4", 5)}})
	p.a.graph.Going.Wait()
	if len(m.jobs) != 3 || m.jobs[2].Model != "acme-small-4" || !a.graph.automation("triage").waitsForNothing() {
		t.Fatalf("it has one again, and what came while it had none hasn't run: %d runs started", len(m.jobs))
	}
	read(llm.Served{Listed: true, Models: []llm.ServedModel{has("acme-large-4", 4)}, Named: map[string]llm.AskedByName{"small": {ID: "acme-small-2026"}}})
	if run := comes("alias"); len(m.jobs) != 4 || run.Outcome != runstatus.OutcomeSuccess || m.jobs[3].Model != "acme-small-2026" {
		t.Fatalf("it has one its list doesn't: %d runs started, and it's recorded as %+v", len(m.jobs), run)
	}
	read(llm.Served{Listed: true, Models: []llm.ServedModel{has("acme-small-5", 6)}})
	read(llm.Served{Unlisted: "it answers, but not in time"})
	if run := comes("slow"); len(m.jobs) != 5 || run.Outcome != runstatus.OutcomeSuccess || m.jobs[4].Model != "acme-small-5" {
		t.Fatalf("it doesn't say which models it has any more: %d runs started, and it's recorded as %+v", len(m.jobs), run)
	}
}
