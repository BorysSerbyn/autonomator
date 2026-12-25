package statustree_test

import (
	"maps"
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
	shows    []runstatus.Entry
}

func (n *node) Name() string                             { return n.key }
func (n *node) Key() string                              { return "thing:" + n.key }
func (n *node) Verdict() statustree.Verdict              { return statustree.Verdict{Problems: n.problems} }
func (n *node) Below() []statustree.Node                 { return n.below }
func (n *node) Shows(*statustree.Tree) []runstatus.Entry { return n.shows }

type paused struct{ node }

func (n *paused) Activity() statustree.Activity {
	return statustree.Activity{Off: true, Idling: true}
}

type running struct{ node }

func (n *running) Activity() statustree.Activity {
	return statustree.Activity{}
}

type elsewhere struct {
	node
	status runstatus.NodeStatus
}

func (n *elsewhere) Judgement() *statustree.Judgement {
	return &statustree.Judgement{Status: n.status, Passes: n.problems}
}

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

	if got := whats(statustree.Reaching(top)); !slices.Equal(got, []string{"on failed", "shared is slow", "unmet isn't there"}) {
		t.Fatalf("below the top: %q", got)
	}
	if got := whats(statustree.Reaching(off)); !slices.Equal(got, []string{"off failed", "shared is slow"}) {
		t.Fatalf("a head shows all of its branch: %q", got)
	}
	if got := statustree.NewTree(time.Time{}).PassedUp(off); len(got) != 0 {
		t.Fatalf("a paused node passed up %q", whats(got))
	}
	if got := statustree.NewTree(time.Time{}).PassedUp(on); len(got) != 3 || got[1].On != shared {
		t.Fatalf("passed up: %+v", got)
	}
	if got := statustree.Unmet([]statustree.Node{on}); len(got) != 1 || got[0].On != unmet {
		t.Fatalf("unmet: %+v", got)
	}
}

func TestTheStatusOfATree(t *testing.T) {
	signIn := &node{key: "google", problems: []problem.Problem{{What: said.T("sign in to google"), Severity: problem.Error, Setup: true, Blocks: true}}}
	brief := &node{key: "brief", problems: []problem.Problem{wrong("brief is slow", problem.Attention)}, below: []statustree.Node{signIn},
		shows: []runstatus.Entry{{Name: "brief", Enabled: true, Health: runstatus.HealthError}}}
	digest := &paused{node{key: "digest", shows: []runstatus.Entry{{Name: "digest"}}}}
	homelab := &elsewhere{node{key: "homelab", problems: []problem.Problem{wrong("homelab: standup failed", problem.Error)}}, runstatus.NodeStatus{Health: runstatus.HealthError}}
	homelab.problems[0].Quiet = true
	top := &node{key: "", below: []statustree.Node{brief, digest, homelab}}
	tree := statustree.NewTree(time.Now())

	s := tree.Snapshot(top, false)
	var names []string
	for _, e := range s.Rows {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"brief", "digest"}) {
		t.Fatalf("rows: %q", names)
	}
	if h := s.Head(); h.Status.Health != runstatus.HealthError || h.Status.Idling || len(s.Reaching()) != 3 || len(h.Problems) != 0 {
		t.Fatalf("the top's node, with nothing wrong of its own: %+v", h)
	}
	if statustree.Find(top, "thing:brief") != brief || statustree.Find(top, "digest") != digest || statustree.Find(top, "") != top || statustree.Find(brief, "digest") != nil {
		t.Fatal("not found by its name or key")
	}

	s = tree.Snapshot(brief, false)
	if len(s.Rows) != 1 || len(s.Nodes) != 2 || s.Reaching()[0].Health != runstatus.HealthAttention {
		t.Fatalf("brief's status: %+v", s)
	}
	if n := s.Nodes[0]; n.Status.Health != runstatus.HealthError || len(n.Problems) != 1 || n.Problems[0].Quiet || s.Held[n.Key] {
		t.Fatalf("brief's node shows its status, with only its own problems on it: %+v", n)
	}
	if s := tree.Snapshot(digest, false); s.Held["thing:digest"] || s.Nodes[0].Status.Health != runstatus.HealthNone {
		t.Fatalf("a paused node: %+v", s)
	}
	if s := tree.Snapshot(digest, true); !s.Held["thing:digest"] {
		t.Fatalf("a node while the daemon gathers everything the first time: %+v", s)
	}
	if s := tree.Snapshot(homelab, false); !s.Head().Problems[0].Quiet || s.Head().Status.Health != runstatus.HealthError {
		t.Fatalf("a problem that's only shown: %+v", s)
	}
}

func TestTheTreeIsEveryNodeOnceWithWhatReachesIt(t *testing.T) {
	signIn := &node{key: "google", problems: []problem.Problem{{What: said.T("sign in to google"), Severity: problem.Error, Setup: true, Blocks: true}}}
	brief := &running{node{key: "brief", problems: []problem.Problem{wrong("brief is slow", problem.Attention)}, below: []statustree.Node{signIn},
		shows: []runstatus.Entry{{Name: "brief", Enabled: true}}}}
	digest := &paused{node{key: "digest", below: []statustree.Node{signIn}}}
	top := &node{key: "top", below: []statustree.Node{brief, digest}}
	s := statustree.NewTree(time.Now()).Snapshot(top, false)
	var keys []string
	for _, n := range s.Nodes {
		keys = append(keys, n.Key)
	}
	if !slices.Equal(keys, []string{"thing:top", "thing:brief", "thing:google", "thing:digest"}) {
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

func (r *row) Shows(t *statustree.Tree) []runstatus.Entry {
	return []runstatus.Entry{{Name: r.key, Problems: problem.Reasons(t.PassedUp(r))}}
}

func TestEverythingTakenFromATreeSaysWhatItReadOnce(t *testing.T) {
	app := &flipping{node: node{key: "app"}}
	brief := &row{node{key: "brief", below: []statustree.Node{app}}}
	homelab := &node{key: "homelab", problems: []problem.Problem{wrong("homelab can't be reached", problem.Error)}}
	own := &node{key: "", below: []statustree.Node{brief}}
	whole := &node{key: "", below: []statustree.Node{brief, homelab}}
	tree := statustree.NewTree(time.Now())
	all, served := tree.Snapshot(whole, false), tree.Snapshot(own, false)
	texts := func(rs []runstatus.Reason) (out []string) {
		for _, r := range rs {
			out = append(out, r.Text)
		}
		return out
	}
	if !slices.Equal(texts(all.Reaching()), []string{"it's closed", "homelab can't be reached"}) || !slices.Equal(texts(served.Reaching()), []string{"it's closed"}) {
		t.Fatalf("whole %q, served %q", texts(all.Reaching()), texts(served.Reaching()))
	}
	if got := texts(all.Rows[0].Problems); !slices.Equal(got, []string{"it's closed"}) {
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

func TestANodeIsGreyOnlyWhileItHasAutomationsAndNoneIsOn(t *testing.T) {
	plugin := &leaf{key: "gmail"}
	off := &paused{node{key: "digest", below: []statustree.Node{plugin}}}
	remote := func(h runstatus.Health) statustree.Node {
		return &elsewhere{node{key: "homelab"}, runstatus.NodeStatus{Health: h, Idling: true}}
	}
	for what, c := range map[string]struct {
		below []statustree.Node
		want  runstatus.Health
	}{
		"no automations":                       {[]statustree.Node{plugin}, runstatus.HealthOK},
		"one, paused":                          {[]statustree.Node{plugin, off}, runstatus.HealthNone},
		"one, on":                              {[]statustree.Node{off, &running{node{key: "brief"}}}, runstatus.HealthOK},
		"mine paused, some on a remote":        {[]statustree.Node{off, remote(runstatus.HealthOK)}, runstatus.HealthOK},
		"mine paused, and so are all a remote": {[]statustree.Node{off, remote(runstatus.HealthNone)}, runstatus.HealthNone},
	} {
		app := &leaf{key: "", below: c.below}
		if got := statustree.NewTree(time.Now()).StatusOf(app).Health; got != c.want {
			t.Errorf("%s: %s, not %s", what, got, c.want)
		}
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

func (n *untrusted) Activity() statustree.Activity {
	return statustree.Activity{Off: true, Idling: true}
}

func TestWhatAPausedNodePassesUpIsListedFirst(t *testing.T) {
	waits := problem.Problem{What: said.T("1 notification waits"), Severity: problem.Attention, PassesPause: true}
	off := &paused{node{key: "notes", problems: []problem.Problem{wrong("notes is slow", problem.Attention), waits}}}
	n := statustree.NewTree(time.Now()).Describe(off)
	if n.Status.Health != runstatus.HealthAttention || len(n.Problems) != 2 || n.Problems[0].Text != "1 notification waits" {
		t.Fatalf("what makes its health comes first: %+v", n)
	}
}

func TestEveryReasonIsOneOfItsNodesOwnProblems(t *testing.T) {
	trust := problem.Problem{What: said.T("notes isn't trusted"), Severity: problem.Error, Setup: true, PassesPause: true, Opens: runstatus.Target{Hook: "notes", Review: true}}
	notes := &untrusted{node{key: "notes", problems: []problem.Problem{wrong("notes failed", problem.Error), trust}}}
	s := statustree.NewTree(time.Now()).Snapshot(&node{key: "", below: []statustree.Node{notes}}, false)
	if len(s.Reaching()) != 1 || !slices.Contains(s.Nodes[1].Problems, s.Reaching()[0]) {
		t.Fatalf("reasons %+v drifted from %+v", s.Reaching(), s.Nodes[1].Problems)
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

	if got := whats(statustree.Reaching(top)); !slices.Equal(got, []string{"tea wants tea"}) {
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
	if s := tree.Snapshot(top, false); s.Head().Status.Idling || s.Head().Status.Health != runstatus.HealthOK || !maps.Equal(s.Held, map[string]bool{"thing:brief": true}) {
		t.Fatalf("one run going: %+v", s)
	}
	if s := tree.Snapshot(digest, false); !s.Head().Status.Idling {
		t.Fatalf("beside what runs: %+v", s)
	}
}

type unjudging struct{ node }

func (*unjudging) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func TestANodeThatNeverJudgesIsToldApartFromOneThatPasses(t *testing.T) {
	tree := statustree.NewTree(time.Now())
	if passes, never := tree.Describe(&node{key: "fine"}), tree.Describe(&unjudging{node{key: "silent"}}); !passes.JudgesItself || never.JudgesItself || passes.Status != never.Status {
		t.Fatalf("one that passes: %+v, one that never judges: %+v", passes, never)
	}
}

type offers struct{ node }

func (n *offers) Offers() any { return "what " + n.key + " can do" }

type consults struct {
	node
	of statustree.Node
}

func (n *consults) Consults() []statustree.Node { return []statustree.Node{n.of} }

func (n *consults) Combined(offered []any) []problem.Problem {
	var out []problem.Problem
	for _, o := range offered {
		out = append(out, wrong("judged from "+o.(string), problem.Attention))
	}
	return out
}

type beingRead struct {
	*offers
	read bool
}

func (n *beingRead) Ready() bool { return n.read }

func TestWhatIsntReadYetOffersNothingAndHoldsWhatIsJudgedFromIt(t *testing.T) {
	backend := &beingRead{&offers{node{key: "backend"}}, false}
	brief, other := &consults{node{key: "brief"}, backend}, &leaf{key: "other"}
	top := &leaf{key: "", below: []statustree.Node{brief, other}}
	for _, read := range []bool{false, true} {
		backend.read = read
		tree := statustree.NewTree(time.Time{})
		if judged, held := len(tree.PassedUp(brief)) > 0, tree.Snapshot(top, false).Held; judged != read || held[brief.Key()] == read || held[other.Key()] {
			t.Errorf("read %v: judged %v, held %v", read, judged, held)
		}
	}
}

func TestWhatIsConsultedOffersButPassesNothingUp(t *testing.T) {
	backend := &offers{node{key: "backend", problems: []problem.Problem{wrong("backend is broken", problem.Error)}}}
	brief := &consults{node{key: "brief"}, backend}
	tree := statustree.NewTree(time.Time{})
	if got := whats(tree.PassedUp(brief)); !slices.Equal(got, []string{"judged from what backend can do"}) {
		t.Fatalf("passed up: %q", got)
	}
	if d := tree.Describe(brief); len(d.Below) != 0 || d.Status.Health != runstatus.HealthAttention {
		t.Fatalf("described: %+v", d)
	}
}
