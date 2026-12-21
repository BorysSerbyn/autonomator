package views_test

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/edge/views"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func tree() *runstatus.Status {
	return &runstatus.Status{Reasons: []runstatus.Reason{{Text: "sign in to google"}}, Summary: "sign in to google", Nodes: []runstatus.Node{
		{Key: "core", Below: []string{"automation:brief", "automation:digest"}, Status: runstatus.NodeStatus{Health: runstatus.HealthError},
			ProblemsBelow: []runstatus.Reason{{Text: "brief is slow", Health: runstatus.HealthAttention}, {Text: "sign in to google", Health: runstatus.HealthError}}},
		{Key: "automation:brief", Status: runstatus.NodeStatus{Health: runstatus.HealthAttention}, Held: true,
			Problems: []runstatus.Reason{{Text: "brief is slow", Health: runstatus.HealthAttention}}},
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
	s := views.StatusAt(tree(), runstatus.DetailAll, views.Hiding{})
	if got := summaries(s); !slices.Equal(got, []string{"sign in to google", "brief is slow", "Paused", "All good", "No automations enabled"}) {
		t.Fatalf("summaries: %q", got)
	}
	if !s.Nodes[1].Held || len(s.Nodes[0].ProblemsBelow) != 2 || len(s.Reasons) != 1 {
		t.Fatalf("all keeps everything: %+v", s)
	}
}

func TestTheTreeKeepsOnlyStatusesAndSummaries(t *testing.T) {
	s := views.StatusAt(tree(), runstatus.DetailTree, views.Hiding{})
	if len(s.Reasons) != 0 || s.Summary != "" || len(s.Nodes) != 5 || len(s.Nodes[0].Below) != 2 {
		t.Fatalf("the tree: %+v", s)
	}
	for _, n := range s.Nodes {
		if n.Summary == "" || n.Problems != nil || n.ProblemsBelow != nil || n.Held {
			t.Fatalf("a node in the tree: %+v", n)
		}
	}
	m := tree()
	m.Nodes = m.Nodes[:1]
	if s := views.StatusAt(m, runstatus.DetailMinimum, views.Hiding{}); s.Nodes[0].Summary != "sign in to google" || s.Nodes[0].Below != nil {
		t.Fatalf("the minimum: %+v", s.Nodes[0])
	}
}
