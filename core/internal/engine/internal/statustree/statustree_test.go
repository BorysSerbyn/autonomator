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

func (n *node) Name() string                            { return n.key }
func (n *node) Key() string                             { return "thing:" + n.key }
func (n *node) Verdict() statustree.Verdict             { return statustree.Verdict{Problems: n.problems} }
func (n *node) Below() []statustree.Node                { return n.below }
func (n *node) Shows(*statustree.Tree) runstatus.Status { return n.shows }

type paused struct{ node }

func (n *paused) Verdict() statustree.RunVerdict {
	return statustree.RunVerdict{Verdict: n.node.Verdict(), Off: true, Idling: true}
}

type running struct{ node }

func (n *running) Verdict() statustree.RunVerdict {
	return statustree.RunVerdict{Verdict: n.node.Verdict()}
}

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
	if n := s.Nodes[0]; n.Health != runstatus.HealthError || len(n.Problems) != 1 || !slices.Equal(n.Unmet, []string{"thing:google"}) || !n.Notifies || n.Held {
		t.Fatalf("brief's node shows its status, with only its own problems on it: %+v", n)
	}
	if n := tree.Status(top, runstatus.DetailAll).Nodes[0]; n.Health != runstatus.HealthError || len(n.Problems) != 0 {
		t.Fatalf("the top's node, with nothing wrong of its own: %+v", n)
	}
	if s := tree.Status(digest, runstatus.DetailAll); s.Health != runstatus.HealthNone || !s.Paused || s.Nodes[0].Held || s.Nodes[0].Health != runstatus.HealthNone {
		t.Fatalf("a paused node: %+v", s)
	}
	if n := tree.Status(homelab, runstatus.DetailAll).Nodes[0]; n.Notifies || n.Health != runstatus.HealthError {
		t.Fatalf("a node that isn't told: %+v", n)
	}
}

func TestTheTreeAtEachLevel(t *testing.T) {
	signIn := &node{key: "google", problems: []problem.Problem{{What: said.T("sign in to google"), Severity: problem.Error, Setup: true, Blocks: true}}}
	brief := &running{node{key: "brief", problems: []problem.Problem{wrong("brief is slow", problem.Attention)}, below: []statustree.Node{signIn},
		shows: runstatus.Status{Entries: []runstatus.Entry{{Name: "brief", Enabled: true}}}}}
	digest := &paused{node{key: "digest", below: []statustree.Node{signIn}}}
	top := &node{key: "top", below: []statustree.Node{brief, digest}}
	tree := statustree.NewTree(time.Now())

	if s := tree.Status(top, runstatus.DetailMinimum); len(s.Nodes) != 1 || len(s.Entries) != 0 || len(s.Reasons) != 2 ||
		s.Nodes[0].Status != (runstatus.NodeStatus{Health: runstatus.HealthError}) || len(s.Nodes[0].ProblemsBelow) != 2 {
		t.Fatalf("minimum is the head alone, with its status: %+v", s)
	}
	s := tree.Status(top, runstatus.DetailTree)
	var keys []string
	for _, n := range s.Nodes {
		keys = append(keys, n.Key)
	}
	if !slices.Equal(keys, []string{"thing:top", "thing:brief", "thing:google", "thing:digest"}) || len(s.Entries) != 0 {
		t.Fatalf("the tree is every node once, the head first: %q", keys)
	}
	if n := s.Nodes[3]; n.Status != (runstatus.NodeStatus{Health: runstatus.HealthNone, Idling: true}) || len(n.Problems) != 0 || len(n.ProblemsBelow) != 0 {
		t.Fatalf("what's off passes nothing up, and so has nothing from below: %+v", n)
	}
	if n := s.Nodes[0]; len(n.Problems) != 0 || len(n.ProblemsBelow) != 2 || n.ProblemsBelow[0].Node != "thing:brief" || n.ProblemsBelow[1].Node != "thing:google" {
		t.Fatalf("what reaches the top from below, each naming its node: %+v", n.ProblemsBelow)
	}
	if n := s.Nodes[1]; len(n.Problems) != 1 || n.Problems[0].Node != "thing:brief" || len(n.ProblemsBelow) != 1 || n.Status.Idling {
		t.Fatalf("brief's own problem and the one from below: %+v", n)
	}
	if r := s.Reasons; r[0].Node != "thing:brief" || r[1].Node != "thing:google" {
		t.Fatalf("each reason names its node: %+v", r)
	}
}

type flipping struct {
	node
	asked int
}

func (n *flipping) Verdict() statustree.Verdict {
	n.asked++
	if n.asked%2 == 1 {
		return statustree.Verdict{Problems: []problem.Problem{{What: said.T("it's closed"), Severity: problem.Error, Blocks: true}}}
	}
	return statustree.Verdict{}
}

func TestAStateChangeMidWalkSaysWhatItRead(t *testing.T) {
	app := &flipping{node: node{key: "app"}}
	if got := statustree.Unmet([]statustree.Node{app}); len(got) != 1 || got[0].On != app {
		t.Fatalf("unmet: %+v", got)
	}
}

type row struct{ node }

func (r *row) Shows(t *statustree.Tree) runstatus.Status {
	return runstatus.Status{Entries: []runstatus.Entry{{Name: r.key, Problems: problem.Reasons(t.PassedUp(r))}}}
}

func TestEverythingTakenFromATreeSaysWhatItReadOnce(t *testing.T) {
	app := &flipping{node: node{key: "app"}}
	brief := &row{node{key: "brief", below: []statustree.Node{app}}}
	homelab := &node{key: "homelab", problems: []problem.Problem{wrong("homelab can't be reached", problem.Error)}}
	own := &node{key: "", below: []statustree.Node{brief}}
	whole := &node{key: "", below: []statustree.Node{brief, homelab}}
	tree := statustree.NewTree(time.Now())
	all, served := tree.Status(whole, runstatus.DetailProblems), tree.Status(own, runstatus.DetailProblems)
	texts := func(rs []runstatus.Reason) (out []string) {
		for _, r := range rs {
			out = append(out, r.Text)
		}
		return out
	}
	if !slices.Equal(texts(all.Reasons), []string{"it's closed", "homelab can't be reached"}) || !slices.Equal(texts(served.Reasons), []string{"it's closed"}) {
		t.Fatalf("whole %q, served %q", texts(all.Reasons), texts(served.Reasons))
	}
	if got := texts(all.Entries[0].Problems); !slices.Equal(got, []string{"it's closed"}) {
		t.Fatalf("the row read the tree again: %q", got)
	}
}

type leaf struct {
	key   string
	below []statustree.Node
}

func (n *leaf) Name() string                { return n.key }
func (n *leaf) Key() string                 { return "leaf:" + n.key }
func (n *leaf) Verdict() statustree.Verdict { return statustree.Verdict{} }
func (n *leaf) Below() []statustree.Node    { return n.below }

func TestOnlyWhatShowsRowsIsGreyWhileNoneIsOn(t *testing.T) {
	signIn := &leaf{key: "google"}
	plugin := &leaf{key: "gmail", below: []statustree.Node{signIn}}
	app := &node{key: "", below: []statustree.Node{plugin}}
	tree := statustree.NewTree(time.Now())
	s := tree.Status(app, runstatus.DetailAll)
	if s.Health != runstatus.HealthNone || s.Nodes[0].Health != runstatus.HealthNone || s.Nodes[1].Health != runstatus.HealthOK {
		t.Fatalf("the app with nothing on: %+v", s)
	}
	if s := tree.Status(plugin, runstatus.DetailLine); s.Health != runstatus.HealthOK {
		t.Fatalf("a plugin with nothing wrong: %+v", s)
	}
}

func TestANameIsWhatShowsRowsBeforeWhatItNeeds(t *testing.T) {
	plugin, automation := &leaf{key: "cal"}, &node{key: "cal"}
	brief := &node{key: "brief", below: []statustree.Node{automation}}
	for _, below := range [][]statustree.Node{{plugin, brief}, {brief, plugin}} {
		top := &node{key: "", below: below}
		if statustree.Find(top, "cal") != automation || statustree.Find(top, "leaf:cal") != plugin {
			t.Fatalf("found by how it's reached: %+v", below)
		}
	}
}

type untrusted struct{ node }

func (n *untrusted) Verdict() statustree.RunVerdict {
	return statustree.RunVerdict{Verdict: n.node.Verdict(), Off: true, Idling: true}
}

func TestEveryReasonIsOneOfItsNodesOwnProblems(t *testing.T) {
	trust := problem.Problem{What: said.T("notes isn't trusted"), Severity: problem.Error, Setup: true, PassesPause: true, Opens: runstatus.Target{Hook: "notes", Review: true}}
	notes := &untrusted{node{key: "notes", problems: []problem.Problem{wrong("notes failed", problem.Error), trust}}}
	s := statustree.NewTree(time.Now()).Status(&node{key: "", below: []statustree.Node{notes}}, runstatus.DetailAll)
	if len(s.Reasons) != 1 || !slices.Contains(s.Nodes[1].Problems, s.Reasons[0]) {
		t.Fatalf("reasons %+v drifted from %+v", s.Reasons, s.Nodes[1].Problems)
	}
}

type offering struct {
	node
	offer string
}

func (o *offering) Offers() any {
	if o.offer == "" {
		return nil
	}
	return o.offer
}

type asking struct {
	node
	wants string
}

func (a *asking) Combined(offered []any) []problem.Problem {
	if slices.Contains(offered, any(a.wants)) {
		return nil
	}
	return []problem.Problem{wrong(a.key+" wants "+a.wants, problem.Error)}
}

func TestWhatTwoNodesJudgeIsCombinedByTheWalk(t *testing.T) {
	far := &offering{node: node{key: "far"}, offer: "tea"}
	silent := &offering{node: node{key: "silent"}}
	near := &offering{node: node{key: "near", below: []statustree.Node{far}}, offer: "coffee"}
	coffee := &asking{node: node{key: "coffee", below: []statustree.Node{near, silent}}, wants: "coffee"}
	tea := &asking{node: node{key: "tea", below: []statustree.Node{near, silent}}, wants: "tea"}
	top := &node{key: "top", below: []statustree.Node{coffee, tea}}

	if got := whats(statustree.ProblemsBelow(top)); !slices.Equal(got, []string{"tea wants tea"}) {
		t.Fatalf("only what the nodes directly below offer counts: %q", got)
	}
	if got := whats(statustree.NewTree(time.Time{}).Combined(coffee)); got != nil {
		t.Fatalf("met by the node below: %q", got)
	}
	if got := statustree.NewTree(time.Time{}).Offered(tea); !slices.Equal(got, []any{"coffee"}) {
		t.Fatalf("a node that offers nothing yet isn't handed over: %q", got)
	}
}

func TestIdlingIsTrueOnlyWhileANodeAndAllBelowItAreAndOnlyANodesOwnRunHoldsIt(t *testing.T) {
	signIn := &leaf{key: "google"}
	brief := &running{node{key: "brief", below: []statustree.Node{signIn}}}
	digest := &paused{node{key: "digest", below: []statustree.Node{signIn}}}
	top := &leaf{key: "", below: []statustree.Node{brief, digest}}
	tree := statustree.NewTree(time.Now())
	if s := tree.Status(top, runstatus.DetailAll); !s.Busy || s.Health != runstatus.HealthOK || s.Nodes[0].Held || !s.Nodes[1].Held || s.Nodes[2].Held || s.Nodes[3].Held {
		t.Fatalf("one run going: %+v", s)
	}
	if s := tree.Status(digest, runstatus.DetailLine); s.Busy {
		t.Fatalf("beside what runs: %+v", s)
	}
}
