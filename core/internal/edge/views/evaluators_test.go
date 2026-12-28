package views_test

import (
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func TestTheDrawingTellsOnlyWhatChangesDidToTheStatus(t *testing.T) {
	const standup = "automation:standup"
	evaluator := func(of, name string, step int, state, outputs []string) engine.EvaluatorFacts {
		return engine.EvaluatorFacts{ListenerFacts: engine.ListenerFacts{Name: of + ": " + name, State: state, Outputs: outputs}, Of: of, Step: step}
	}
	ran := func(name string, after time.Duration) engine.RanFacts {
		return engine.RanFacts{Evaluator: name, After: after, New: true}
	}
	paused, waits := standup+": paused", standup+": waiting to be listed"
	verdict, status := ran(standup+": verdict", time.Millisecond), ran(standup+": status", 2*time.Millisecond)
	facts := &engine.EvaluatorsFacts{
		Each: []engine.EvaluatorFacts{
			evaluator(standup, "verdict", 1, []string{paused}, nil),
			evaluator(standup, "status", 2, nil, []string{standup + ": verdict"}),
			evaluator("core", "status", 3, nil, []string{standup + ": status"}),
			evaluator("core", "what the watch shows", 4, nil, []string{"core: status"}),
			evaluator("core", "the automations", 3, []string{waits}, []string{standup + ": status"}),
		},
		Reporters: []engine.ListenerFacts{
			{Name: "show the watch", Outputs: []string{"core: what the watch shows"}},
			{Name: "show the automations", Outputs: []string{"core: the automations"}},
		},
		Changes: []engine.ChangeFacts{
			{Began: time.Unix(2, 0), State: []string{waits}, Ran: []engine.RanFacts{ran("core: the automations", time.Millisecond)}},
			{Began: time.Unix(1, 0), State: []string{paused, waits}, Ran: []engine.RanFacts{verdict, status, ran("core: the automations", 9*time.Millisecond)}},
		},
	}
	is := &engine.StatusFacts{Status: runstatus.Status{Nodes: []runstatus.Node{{Key: "core", Below: []string{standup}}, {Key: standup, Name: "standup"}}}}
	is.Evaluators = facts
	changes := views.StatusAt(is, runstatus.DetailEvaluators, views.HowDrawn{}).Graph.Evaluators.Changes
	if len(changes) != 1 {
		t.Fatalf("of a change the status had a part in, and one it hadn't, it tells of %+v", changes)
	}
	if c := changes[0]; c.What != "whether it's paused" || c.Took != "2 of 4 evaluators ran, in 2.0 ms" || !slices.Equal(c.Play.State, []string{"state of automation:standup"}) {
		t.Errorf("the status's part in what else changed too: %+v", c)
	}
}
