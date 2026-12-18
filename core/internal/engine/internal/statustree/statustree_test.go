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
	shows    runstatus.Status
}

func (n *node) Name() string                     { return n.key }
func (n *node) Key() string                      { return "thing:" + n.key }
func (n *node) Target() runstatus.Target         { return runstatus.Target{Action: "show-app"} }
func (n *node) Problems() []problem.Problem      { return n.problems }
func (n *node) Below() []statustree.Node         { return n.below }
func (n *node) Shows(time.Time) runstatus.Status { return n.shows }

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

func TestTheStatusOfATree(t *testing.T) {
	signIn := &node{key: "google", problems: []problem.Problem{{What: said.T("sign in to google"), Severity: problem.Error, Setup: true, Blocks: true}}}
	brief := &node{key: "brief", problems: []problem.Problem{wrong("brief is slow", problem.Attention)}, below: []statustree.Node{signIn},
		shows: runstatus.Status{Entries: []runstatus.Entry{{Name: "brief", Enabled: true, Health: runstatus.HealthError}}}}
	digest := &paused{node{key: "digest", shows: runstatus.Status{Entries: []runstatus.Entry{{Name: "digest"}}}}}
	homelab := &quiet{node{key: "homelab", problems: []problem.Problem{wrong("homelab: standup failed", problem.Error)},
		shows: runstatus.Status{Remotes: []runstatus.Remote{{Name: "homelab"}}, Entries: []runstatus.Entry{
			{Name: "homelab:standup", Remote: "homelab", Enabled: true, Running: true}, {Name: "homelab:alpha", Remote: "homelab", Enabled: true}}}}}
	top := &node{key: "", below: []statustree.Node{brief, digest, homelab}}
	tree := statustree.NewTree(time.Now())

	s := tree.Status(top, runstatus.DetailProblems)
	var names []string
	for _, e := range s.Entries {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"homelab:standup", "brief", "digest", "homelab:alpha"}) {
		t.Fatalf("entries: %q", names)
	}
	if s.Health != runstatus.HealthError || !s.Busy || s.Setup != 1 || s.Open.Action != "show-setup" || len(s.Remotes) != 1 || len(s.Reasons) != 3 || s.Nodes != nil {
		t.Fatalf("the app's status: %+v", s)
	}
	if statustree.Find(top, "thing:brief") != brief || statustree.Find(top, "digest") != digest || statustree.Find(top, "") != top || statustree.Find(brief, "digest") != nil {
		t.Fatal("not found by its name or key")
	}

	s = tree.Status(brief, runstatus.DetailAll)
	if len(s.Entries) != 1 || len(s.Remotes) != 0 || len(s.Nodes) != 2 || s.Health != runstatus.HealthError || s.Reasons[0].Health != runstatus.HealthAttention {
		t.Fatalf("brief's status: %+v", s)
	}
	if n := s.Nodes[0]; n.Health != runstatus.HealthAttention || !slices.Equal(n.Unmet, []string{"thing:google"}) || !n.Notifies || n.Held {
		t.Fatalf("brief's node: %+v", n)
	}
	if s := tree.Status(digest, runstatus.DetailAll); s.Health != runstatus.HealthNone || !s.Nodes[0].Held {
		t.Fatalf("a paused node: %+v", s)
	}
	if n := tree.Status(homelab, runstatus.DetailAll).Nodes[0]; n.Notifies || n.Health != runstatus.HealthError {
		t.Fatalf("a node that isn't told: %+v", n)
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
