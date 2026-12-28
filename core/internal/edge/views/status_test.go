package views_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func statusAt(s *runstatus.Status, detail runstatus.Detail, how views.HowDrawn) *runstatus.Status {
	return statusesAt(detail, how)(s)
}

func statusesAt(detail runstatus.Detail, how views.HowDrawn) func(*runstatus.Status) *runstatus.Status {
	shown := views.StatusesAt(detail, how)
	return func(s *runstatus.Status) *runstatus.Status { return shown(&engine.StatusFacts{Status: *s}) }
}

func tree() *runstatus.Status {
	return &runstatus.Status{Nodes: []runstatus.Node{
		{Key: "core", Below: []string{"automation:brief", "automation:digest"}, Status: runstatus.NodeStatus{Health: runstatus.HealthError},
			ProblemsBelow: []runstatus.Reason{{Text: "brief is slow", Health: runstatus.HealthAttention}, {Text: "sign in to google", Health: runstatus.HealthError}}},
		{Key: "automation:brief", Status: runstatus.NodeStatus{Health: runstatus.HealthAttention},
			Problems: []runstatus.Reason{{Text: "brief is slow", Health: runstatus.HealthAttention}}},
		{Key: "automation:backup", Status: runstatus.NodeStatus{Health: runstatus.HealthOK, Idling: true}, Says: said.T("Next: tomorrow 09:20")},
		{Key: "automation:digest", Status: runstatus.NodeStatus{Health: runstatus.HealthNone, Idling: true}},
		{Key: "plugin:calendar", Status: runstatus.NodeStatus{Health: runstatus.HealthOK, Idling: true}},
		{Key: "remote:homelab", Status: runstatus.NodeStatus{Health: runstatus.HealthNone, Idling: true}},
	}}
}

func summaries(s *runstatus.Status) []string {
	var out []string
	for _, n := range s.Nodes {
		out = append(out, n.Summary)
	}
	return out
}

func TestEachNodeSaysItsWorstOfItsColour(t *testing.T) {
	s := statusAt(tree(), runstatus.DetailAll, views.HowDrawn{})
	if got := summaries(s); !slices.Equal(got, []string{"sign in to google", "brief is slow", "Next: tomorrow 09:20", "Paused", "All good", "No automations enabled"}) {
		t.Fatalf("summaries: %q", got)
	}
	if len(s.Nodes[0].ProblemsBelow) != 2 || len(s.Nodes[1].Problems) != 1 || !s.Nodes[2].Says.IsZero() {
		t.Fatalf("all keeps every problem, and says what a node says of itself only in its summary: %+v", s)
	}
}

func TestWordingAStatusLeavesItAsItWas(t *testing.T) {
	for _, detail := range runstatus.Details {
		s := tree()
		statusAt(s, detail, views.HowDrawn{})
		if !reflect.DeepEqual(s, tree()) {
			t.Fatalf("worded at %s, it was changed: %+v", detail, s)
		}
	}
}

func TestTheTreeKeepsOnlyStatusesAndSummaries(t *testing.T) {
	s := statusAt(tree(), runstatus.DetailTree, views.HowDrawn{})
	if len(s.Nodes) != 6 || len(s.Nodes[0].Below) != 2 {
		t.Fatalf("the tree: %+v", s)
	}
	for _, n := range s.Nodes {
		if n.Summary == "" || n.Problems != nil || n.ProblemsBelow != nil {
			t.Fatalf("a node in the tree: %+v", n)
		}
	}
	m := tree()
	m.Nodes = m.Nodes[:1]
	if s := statusAt(m, runstatus.DetailMinimum, views.HowDrawn{}); s.Nodes[0].Summary != "sign in to google" || s.Nodes[0].Below != nil {
		t.Fatalf("the minimum: %+v", s.Nodes[0])
	}
}
