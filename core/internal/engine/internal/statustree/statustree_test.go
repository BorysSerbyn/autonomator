package statustree_test

import (
	"slices"
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type node struct {
	key      string
	problems []problem.Problem
	below    []statustree.Node
}

func (n *node) Name() string                { return n.key }
func (n *node) Key() string                 { return "thing:" + n.key }
func (n *node) Target() runstatus.Target    { return runstatus.Target{Action: "show-app"} }
func (n *node) Problems() []problem.Problem { return n.problems }
func (n *node) Below() []statustree.Node    { return n.below }

type paused struct{ node }

func (*paused) Passing([]problem.Problem) ([]problem.Problem, bool) { return nil, false }
func (*paused) Held() bool                                          { return true }

type quiet struct{ node }

func (*quiet) Notifies() bool { return false }

func wrong(what string, s problem.Severity) problem.Problem {
	return problem.Problem{What: said.T(what), Severity: s}
}

func whats(ps []problem.Problem) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.What.String())
	}
	return out
}

func TestWhatPassesUp(t *testing.T) {
	beyond := &node{key: "beyond", problems: []problem.Problem{wrong("beyond is broken", problem.Error)}}
	unmet := &node{key: "unmet", problems: []problem.Problem{{What: said.T("unmet isn't there"), Severity: problem.Error, Blocks: true}}, below: []statustree.Node{beyond}}
	shared := &node{key: "shared", problems: []problem.Problem{wrong("shared is slow", problem.Attention)}}
	on := &node{key: "on", problems: []problem.Problem{wrong("on failed", problem.Error)}, below: []statustree.Node{shared, unmet}}
	off := &paused{node{key: "off", problems: []problem.Problem{wrong("off failed", problem.Error)}, below: []statustree.Node{shared}}}
	top := &node{key: "top", below: []statustree.Node{on, off}}

	if got := whats(statustree.ProblemsBelow(top)); !slices.Equal(got, []string{"on failed", "shared is slow", "unmet isn't there"}) {
		t.Fatalf("below the top: %q", got)
	}
	if got := whats(statustree.ProblemsBelow(off)); !slices.Equal(got, []string{"off failed", "shared is slow"}) {
		t.Fatalf("a head shows all of its branch: %q", got)
	}
	if got := statustree.PassedUp(off); len(got) != 0 {
		t.Fatalf("a paused node passed up %q", whats(got))
	}
	if got := statustree.PassedUp(on); len(got) != 3 || got[1].On != shared {
		t.Fatalf("passed up: %+v", got)
	}
	if got := statustree.Unmet([]statustree.Node{on}); len(got) != 1 || got[0].On != unmet {
		t.Fatalf("unmet: %+v", got)
	}
}

func TestHealth(t *testing.T) {
	attention := runstatus.Reason{Text: "a", Health: runstatus.HealthAttention}
	failed := runstatus.Reason{Text: "e", Health: runstatus.HealthError}
	for _, c := range []struct {
		reasons []runstatus.Reason
		on      bool
		want    runstatus.Health
	}{
		{nil, true, runstatus.HealthOK},
		{nil, false, runstatus.HealthNone},
		{[]runstatus.Reason{attention}, false, runstatus.HealthAttention},
		{[]runstatus.Reason{attention, failed}, true, runstatus.HealthError},
	} {
		if got := statustree.Health(c.reasons, c.on); got != c.want {
			t.Errorf("%+v, on %v: %s, want %s", c.reasons, c.on, got, c.want)
		}
	}
	if w := statustree.Worst([]runstatus.Reason{attention, failed}); w == nil || w.Text != "e" {
		t.Fatalf("worst: %+v", w)
	}
}

func TestTheStatusOfATree(t *testing.T) {
	signIn := &node{key: "google", problems: []problem.Problem{{What: said.T("sign in to google"), Severity: problem.Error, Setup: true, Blocks: true}}}
	brief := &node{key: "brief", below: []statustree.Node{signIn}}
	digest := &paused{node{key: "digest"}}
	remote := &quiet{node{key: "homelab", problems: []problem.Problem{wrong("homelab: standup failed", problem.Error)}}}
	top := &quiet{node{key: "", below: []statustree.Node{brief, digest, remote}}}
	tree := statustree.Tree{Top: top, Waiting: 2, Entries: map[statustree.Node][]runstatus.Entry{
		brief:  {{Name: "brief", Enabled: true, Health: runstatus.HealthError}},
		digest: {{Name: "digest"}},
		remote: {{Name: "homelab:standup", Remote: "homelab", Enabled: true, Running: true}, {Name: "homelab:alpha", Remote: "homelab", Enabled: true}},
	}, Remotes: map[statustree.Node]runstatus.Remote{remote: {Name: "homelab"}}}

	s := tree.Status("", runstatus.DetailProblems)
	var names []string
	for _, e := range s.Entries {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"homelab:standup", "brief", "digest", "homelab:alpha"}) {
		t.Fatalf("entries: %q", names)
	}
	if s.Health != runstatus.HealthError || !s.Busy || s.Setup != 1 || s.Open.Action != "show-setup" || s.PendingAcknowledgements != 2 || len(s.Remotes) != 1 || len(s.Reasons) != 2 || s.Nodes != nil {
		t.Fatalf("the app's status: %+v", s)
	}

	s = tree.Status("thing:brief", runstatus.DetailAll)
	if s.PendingAcknowledgements != 0 || len(s.Entries) != 1 || len(s.Remotes) != 0 || len(s.Nodes) != 2 {
		t.Fatalf("brief's status: %+v", s)
	}
	if n := s.Nodes[0]; n.Health != runstatus.HealthOK || !slices.Equal(n.Unmet, []string{"thing:google"}) || !n.Notifies || n.Held {
		t.Fatalf("brief's node: %+v", n)
	}
	if n := tree.Status("digest", runstatus.DetailAll).Nodes[0]; !n.Held {
		t.Fatalf("a paused node isn't held: %+v", n)
	}
	if n := tree.Status("homelab", runstatus.DetailAll).Nodes[0]; n.Notifies || n.Health != runstatus.HealthError {
		t.Fatalf("a quiet node: %+v", n)
	}
	tree.Gathering = true
	if n := tree.Status("google", runstatus.DetailAll).Nodes[0]; !n.Held {
		t.Fatalf("held while gathering: %+v", n)
	}
	if tree.Status("nothing", runstatus.DetailProblems) != nil {
		t.Fatal("a status for nothing")
	}
}

func TestAStatusIsUpdatedOnlyWhenItChanges(t *testing.T) {
	t0 := time.Date(2026, 11, 18, 9, 30, 0, 0, time.UTC)
	top := &node{key: ""}
	tree := statustree.Tree{Top: top}
	first := statustree.Next(nil, tree.Status("", runstatus.DetailProblems), t0, t0.Add(time.Minute))
	again := statustree.Next(first, tree.Status("", runstatus.DetailProblems), t0.Add(time.Second), t0.Add(2*time.Minute))
	if !again.UpdatedAt.Equal(t0) || !again.ValidUntil.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("unchanged: updated %v, valid until %v", again.UpdatedAt, again.ValidUntil)
	}
	top.problems = []problem.Problem{wrong("it broke", problem.Error)}
	if changed := statustree.Next(again, tree.Status("", runstatus.DetailProblems), t0.Add(2*time.Second), t0.Add(2*time.Minute)); !changed.UpdatedAt.Equal(t0.Add(2 * time.Second)) {
		t.Fatalf("changed: updated %v", changed.UpdatedAt)
	}
}

type flipping struct {
	node
	asked int
}

func (n *flipping) Problems() []problem.Problem {
	n.asked++
	if n.asked%2 == 1 {
		return []problem.Problem{{What: said.T("it's closed"), Severity: problem.Error, Blocks: true}}
	}
	return nil
}

func TestAStateChangeMidWalkSaysWhatItRead(t *testing.T) {
	app := &flipping{node: node{key: "app"}}
	if got := statustree.Unmet([]statustree.Node{app}); len(got) != 1 || got[0].On != app {
		t.Fatalf("unmet: %+v", got)
	}
}
