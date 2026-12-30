package statustree_test

import (
	"slices"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type (
	status  = statustree.Status
	verdict = statustree.Verdict
)

type node string

func (n node) Name() string { return string(n) }
func (n node) Key() string  { return "thing:" + string(n) }

func is(name string, v verdict, below ...*status) *status {
	return statustree.StatusOf(node(name), v, below)
}

var (
	off     = &statustree.Activity{Off: true}
	on      = &statustree.Activity{}
	running = &statustree.Activity{Busy: true}
)

type row struct{ entry runstatus.Entry }

func (r row) Shown(*status) (*runstatus.Entry, said.Text) { return &r.entry, said.Text{} }

func wrong(what string, s problem.Severity) problem.Problem {
	return problem.Problem{What: said.T(what), Severity: s}
}

func has(ps ...problem.Problem) verdict { return verdict{Problems: ps} }

func turned(a *statustree.Activity, ps ...problem.Problem) verdict {
	return verdict{Problems: ps, Runs: a}
}

func whats(ps []problem.Problem) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.What.String())
	}
	return out
}

func TestWhatPassesUp(t *testing.T) {
	beyond := is("beyond", has(wrong("beyond is broken", problem.Error)))
	unmet := is("unmet", has(problem.Problem{What: said.T("unmet isn't there"), Severity: problem.Error, HidesBelow: true}), beyond)
	shared := is("shared", has(wrong("shared is slow", problem.Attention)))
	runs := is("on", has(wrong("on failed", problem.Error)), shared, unmet)
	paused := is("off", turned(off, wrong("off failed", problem.Error)), shared)
	top := is("top", verdict{}, runs, paused)

	if got := whats(statustree.Reaching(top)); !slices.Equal(got, []string{"on failed", "shared is slow", "unmet isn't there"}) {
		t.Fatalf("below the top: %q", got)
	}
	if got := whats(statustree.Reaching(paused)); !slices.Equal(got, []string{"off failed", "shared is slow"}) {
		t.Fatalf("a head shows all of its branch: %q", got)
	}
	if got := paused.PassedUp(); len(got) != 0 {
		t.Fatalf("a paused node passed up %q", whats(got))
	}
	if got := runs.PassedUp(); len(got) != 3 || got[1].On != shared.Of {
		t.Fatalf("passed up: %+v", got)
	}
	if got := statustree.DeepestRed(runs); got != beyond {
		t.Fatalf("unmet: %+v", got)
	}
}

func TestWhatsRedBelowSomethingIsSaidOnceAndNotTwiceByWhatNeedsIt(t *testing.T) {
	unusable := func(what string, setup bool) verdict {
		return verdict{Untrusted: setup, Problems: []problem.Problem{{What: said.T(what), Severity: problem.Error, Setup: setup, HidesBelow: true}}}
	}
	app := is("app", unusable("app isn't there", false))
	stream := is("stream", unusable("stream isn't trusted", true), app)
	hidden := is("hidden", unusable("said by what's above it", false))
	plugin := is("plugin", unusable("plugin can't be reached", false), hidden, is("tools", unusable("tools aren't trusted", true)))
	source := is("source", turned(on, wrong("source failed", problem.Error)), is("slow", has(wrong("slow", problem.Error))))
	off := turned(off, wrong("supplier failed", problem.Error))
	off.Paused = new(wrong("supplier is paused", problem.Error))
	supplier := is("supplier", off, app, source)
	well := is("well", turned(on, wrong("well is late", problem.Attention)))
	below := []*statustree.Status{stream, plugin, supplier, well}

	if got := whats(statustree.AllRed(below...)); !slices.Equal(got, []string{"stream isn't trusted", "app isn't there", "plugin can't be reached", "supplier failed", "source failed", "slow"}) {
		t.Errorf("red below: %q", got)
	}
	if got := whats(statustree.Untrusted(below...)); !slices.Equal(got, []string{"stream isn't trusted", "tools aren't trusted"}) {
		t.Errorf("a yes would settle %q", got)
	}
	if got := statustree.Paused(below...); !slices.Equal(got, []*statustree.Status{supplier}) {
		t.Errorf("paused: %+v", got)
	}
}

func TestTheStatusOfATree(t *testing.T) {
	signIn := is("google", has(problem.Problem{What: said.T("sign in to google"), Severity: problem.Error, Setup: true, HidesBelow: true}))
	brief := is("brief", verdict{Problems: has(wrong("brief is slow", problem.Attention)).Problems, Shows: row{runstatus.Entry{Name: "brief", Enabled: true}}}, signIn)
	digest := is("digest", verdict{Runs: off, Shows: row{runstatus.Entry{Name: "digest"}}})
	failed := wrong("homelab: standup failed", problem.Error)
	failed.Quiet = true
	homelab := is("homelab", verdict{Problems: []problem.Problem{failed}, Elsewhere: &statustree.Judgement{Status: runstatus.NodeStatus{Health: runstatus.HealthError}, Passes: []problem.Problem{failed}}})
	top := is("", verdict{}, brief, digest, homelab)

	s := top.Snapshot(false)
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

	s = brief.Snapshot(false)
	if len(s.Rows) != 1 || len(s.Nodes) != 2 || s.Reaching()[0].Health != runstatus.HealthAttention {
		t.Fatalf("brief's status: %+v", s)
	}
	if n := s.Nodes[0]; n.Status.Health != runstatus.HealthError || len(n.Problems) != 1 || n.Problems[0].Quiet || s.Held[n.Key] {
		t.Fatalf("brief's node shows its status, with only its own problems on it: %+v", n)
	}
	if s := digest.Snapshot(false); s.Held["thing:digest"] || s.Nodes[0].Status.Health != runstatus.HealthNone {
		t.Fatalf("a paused node: %+v", s)
	}
	if s := digest.Snapshot(true); !s.Held["thing:digest"] {
		t.Fatalf("a node while the daemon gathers everything the first time: %+v", s)
	}
	if s := homelab.Snapshot(false); !s.Head().Problems[0].Quiet || s.Head().Status.Health != runstatus.HealthError {
		t.Fatalf("a problem that's only shown: %+v", s)
	}
}

func TestTheTreeIsEveryNodeOnceWithWhatReachesIt(t *testing.T) {
	signIn := is("google", has(problem.Problem{What: said.T("sign in to google"), Severity: problem.Error, Setup: true, HidesBelow: true}))
	brief := is("brief", turned(running, wrong("brief is slow", problem.Attention)), signIn)
	s := is("top", verdict{}, brief, is("digest", turned(off), signIn)).Snapshot(false)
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

func TestANodeIsGreyOnlyWhileItHasAutomationsAndNoneIsOn(t *testing.T) {
	plugin := is("gmail", verdict{})
	paused := is("digest", turned(off), plugin)
	remote := func(h runstatus.Health) *status {
		return is("homelab", verdict{Elsewhere: &statustree.Judgement{Status: runstatus.NodeStatus{Health: h, Idling: true}}})
	}
	for what, c := range map[string]struct {
		below []*status
		want  runstatus.Health
	}{
		"no automations":                       {[]*status{plugin}, runstatus.HealthOK},
		"one, paused":                          {[]*status{plugin, paused}, runstatus.HealthNone},
		"one, on":                              {[]*status{paused, is("brief", turned(on))}, runstatus.HealthOK},
		"mine paused, some on a remote":        {[]*status{paused, remote(runstatus.HealthOK)}, runstatus.HealthOK},
		"mine paused, and so are all a remote": {[]*status{paused, remote(runstatus.HealthNone)}, runstatus.HealthNone},
	} {
		if got := is("", verdict{}, c.below...).Is().Health; got != c.want {
			t.Errorf("%s: %s, not %s", what, got, c.want)
		}
	}
}

type plugin struct{ node }

func (p plugin) Key() string { return "plugin:" + p.Name() }

func TestANameIsAnAutomationsBeforeItsOfWhatItNeeds(t *testing.T) {
	needed, automation := statustree.StatusOf(plugin{"cal"}, verdict{}, nil), is("cal", turned(on))
	brief := is("brief", turned(on), automation)
	for _, below := range [][]*status{{needed, brief}, {brief, needed}} {
		top := is("", verdict{}, below...)
		if statustree.Find(top, "cal") != automation || statustree.Find(top, "plugin:cal") != needed {
			t.Fatalf("found by how it's reached: %+v", below)
		}
	}
}

func TestWhatAPausedNodePassesUpIsListedFirst(t *testing.T) {
	waits := problem.Problem{What: said.T("1 notification waits"), Severity: problem.Attention, PassesPause: true}
	n := is("notes", turned(off, wrong("notes is slow", problem.Attention), waits)).Describe()
	if n.Status.Health != runstatus.HealthAttention || len(n.Problems) != 2 || n.Problems[0].Text != "1 notification waits" {
		t.Fatalf("what makes its health comes first: %+v", n)
	}
}

func TestEveryReasonIsOneOfItsNodesOwnProblems(t *testing.T) {
	trust := problem.Problem{What: said.T("notes isn't trusted"), Severity: problem.Error, Setup: true, PassesPause: true, Opens: runstatus.Target{Hook: "notes", Review: true}}
	s := is("", verdict{}, is("notes", turned(off, wrong("notes failed", problem.Error), trust))).Snapshot(false)
	if len(s.Reaching()) != 1 || !slices.Contains(s.Nodes[1].Problems, s.Reaching()[0]) {
		t.Fatalf("reasons %+v drifted from %+v", s.Reaching(), s.Nodes[1].Problems)
	}
}

type wants string

func (w wants) Combined(offered []any) []problem.Problem {
	if slices.Contains(offered, any(string(w))) {
		return nil
	}
	return []problem.Problem{wrong("no "+string(w), problem.Error)}
}

func offers(what string) *statustree.Offer { return &statustree.Offer{Of: what} }

func TestWhatTwoNodesJudgeIsCombined(t *testing.T) {
	near := is("near", verdict{Offers: offers("coffee")}, is("far", verdict{Offers: offers("tea")}))
	silent := is("silent", verdict{Offers: &statustree.Offer{}})
	coffee, tea := is("coffee", verdict{Combines: wants("coffee")}, near, silent), is("tea", verdict{Combines: wants("tea")}, near, silent)

	if got := whats(statustree.Reaching(is("top", verdict{}, coffee, tea))); !slices.Equal(got, []string{"no tea"}) {
		t.Fatalf("only what the nodes directly below offer counts: %q", got)
	}
	if got := statustree.Offered(tea.Below); !slices.Equal(got, []any{"coffee"}) {
		t.Fatalf("a node that offers nothing yet isn't handed over: %q", got)
	}
}

func TestIdlingIsTrueOnlyWhileANodeAndAllBelowItAreAndARunHoldsNothingBack(t *testing.T) {
	signIn := is("google", verdict{})
	digest := is("digest", turned(off), signIn)
	top := is("", verdict{}, is("brief", turned(running), signIn), digest)
	if s := top.Snapshot(false); s.Head().Status.Idling || s.Head().Status.Health != runstatus.HealthOK || len(s.Held) > 0 {
		t.Fatalf("one run going: %+v", s)
	}
	if s := digest.Snapshot(false); !s.Head().Status.Idling {
		t.Fatalf("beside what runs: %+v", s)
	}
}

func TestANodeThatNeverJudgesIsToldApartFromOneThatPasses(t *testing.T) {
	if passes, never := is("fine", verdict{}).Describe(), is("silent", verdict{OnNothing: true}).Describe(); !passes.JudgesItself || never.JudgesItself || passes.Status != never.Status {
		t.Fatalf("one that passes: %+v, one that never judges: %+v", passes, never)
	}
}

func TestWhatIsntReadYetOffersNothingAndHoldsWhatIsJudgedFromIt(t *testing.T) {
	for _, read := range []bool{false, true} {
		brief, other := is("brief", verdict{Combines: wants("tea")}, is("backend", verdict{NotTakenIn: !read, Offers: offers("coffee")})), is("other", verdict{})
		if held := is("", verdict{}, brief, other).Snapshot(false).Held; held["thing:brief"] == read || held["thing:other"] || read != (len(statustree.Offered(brief.Below)) == 1) {
			t.Errorf("read %v: held %v", read, held)
		}
	}
}
