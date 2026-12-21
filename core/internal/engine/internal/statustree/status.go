package statustree

import (
	"cmp"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Shower interface {
	Shows(t *Tree) runstatus.Status
}

type Updater interface {
	Updated() *runstatus.Updated
}

type Tree struct {
	now      time.Time
	asked    map[Node]RunVerdict
	combined map[Node][]problem.Problem
	shown    map[Node]runstatus.Status
	under    map[Node][]Node
	judged   map[Node]*judged
}

type judged struct {
	runstatus.NodeStatus
	up      []Node
	worst   int
	runs    bool
	someOn  bool
	judging bool
}

func NewTree(now time.Time) *Tree {
	return &Tree{now: now, asked: map[Node]RunVerdict{}, combined: map[Node][]problem.Problem{}, shown: map[Node]runstatus.Status{},
		under: map[Node][]Node{}, judged: map[Node]*judged{}}
}

func (t *Tree) below(n Node) []Node {
	ns, ok := t.under[n]
	if !ok {
		ns = n.Below()
		t.under[n] = ns
	}
	return ns
}

func (t *Tree) verdict(n Node) RunVerdict {
	v, ok := t.asked[n]
	if !ok {
		v = VerdictOf(n)
		v.Problems = append(slices.Clone(v.Problems), t.Combined(n)...)
		t.asked[n] = v
	}
	return v
}

func (t *Tree) judge(n Node) *judged {
	if j, ok := t.judged[n]; ok {
		if j.judging {
			return &judged{NodeStatus: runstatus.NodeStatus{Idling: true}}
		}
		return j
	}
	j := &judged{judging: true}
	t.judged[n] = j
	v := t.verdict(n)
	own, passesBelow := t.passed(n)
	_, runs := n.(RunNode)
	j.up, j.Idling, j.runs, j.someOn, j.worst = []Node{n}, v.Idling, runs, runs && !v.Off, worst(own)
	passesBelow = passesBelow && problem.Blocking(own) == nil
	for _, b := range t.below(n) {
		below := t.judge(b)
		j.Idling = j.Idling && below.Idling
		if !runs {
			j.runs, j.someOn = j.runs || below.runs, j.someOn || below.someOn
		}
		if passesBelow {
			j.worst = max(j.worst, below.worst)
			for _, m := range below.up {
				if !slices.Contains(j.up, m) {
					j.up = append(j.up, m)
				}
			}
		}
	}
	j.judging = false
	if _, shows := n.(Shower); shows && !runs {
		entries := t.shows(n).Entries
		j.runs, j.someOn = true, j.someOn || slices.ContainsFunc(entries, func(e runstatus.Entry) bool { return e.Enabled })
		j.Idling = j.Idling && !slices.ContainsFunc(entries, func(e runstatus.Entry) bool { return e.Running })
	}
	j.Health = health(j.worst, j.someOn || !j.runs)
	if g, ok := n.(Judged); ok {
		j.NodeStatus = g.Given().Status
	}
	return j
}

func (t *Tree) passed(n Node) ([]problem.Problem, bool) {
	if g, ok := n.(Judged); ok {
		return g.Given().Passes, true
	}
	return t.verdict(n).passed()
}

func health(worst int, on bool) runstatus.Health {
	switch {
	case worst == 2:
		return runstatus.HealthError
	case worst == 1:
		return runstatus.HealthAttention
	case on:
		return runstatus.HealthOK
	}
	return runstatus.HealthNone
}

func worst(ps []problem.Problem) int {
	w := 0
	for _, p := range ps {
		switch p.Severity {
		case problem.Error:
			return 2
		case problem.Attention:
			w = 1
		}
	}
	return w
}

func (t *Tree) problemsOf(nodes, showingAll []Node) []problem.Problem {
	var out []problem.Problem
	for _, n := range nodes {
		ps, _ := t.passed(n)
		if slices.Contains(showingAll, n) {
			ps = t.verdict(n).Problems
		}
		for _, p := range ps {
			p.On = n
			out = append(out, p)
		}
	}
	return out
}

func (t *Tree) StatusOf(n Node) runstatus.NodeStatus { return t.judge(n).NodeStatus }

func (t *Tree) Offered(n Node) []any {
	var out []any
	for _, b := range t.below(n) {
		if o, ok := b.(Offerer); ok {
			if offer := o.Offers(); offer != nil {
				out = append(out, offer)
			}
		}
	}
	return out
}

func (t *Tree) Combined(n Node) []problem.Problem {
	c, combines := n.(Combiner)
	ps, ok := t.combined[n]
	if combines && !ok {
		ps = c.Combined(t.Offered(n))
		t.combined[n] = ps
	}
	return ps
}

func (t *Tree) shows(n Node) runstatus.Status {
	s, ok := t.shown[n]
	if sh, shows := n.(Shower); !ok && shows {
		s = sh.Shows(t)
		t.shown[n] = s
	}
	return s
}

func (t *Tree) Now() time.Time { return t.now }

func (t *Tree) ProblemsBelow(heads ...Node) []problem.Problem {
	var nodes []Node
	add := func(ns ...Node) {
		for _, n := range ns {
			if !slices.Contains(nodes, n) {
				nodes = append(nodes, n)
			}
		}
	}
	for _, h := range heads {
		add(h)
		if problem.Blocking(t.verdict(h).Problems) == nil {
			for _, b := range t.below(h) {
				add(t.judge(b).up...)
			}
		}
	}
	return t.problemsOf(nodes, heads)
}

func (t *Tree) PassedUp(n Node) []problem.Problem { return t.problemsOf(t.judge(n).up, nil) }

func (t *Tree) Unmet(ns []Node) []problem.Problem { return t.unmet(ns) }

func Find(top Node, name string) Node {
	if name == "" {
		return top
	}
	var called []Node
	NewTree(time.Time{}).walk([]Node{top}, func(n Node) bool {
		if n.Key() == name || n.Name() == name {
			called = append(called, n)
		}
		return true
	})
	if len(called) == 0 {
		return nil
	}
	return slices.MinFunc(called, func(a, b Node) int {
		return cmp.Or(preference(a, name)-preference(b, name), cmp.Compare(a.Key(), b.Key()))
	})
}

func preference(n Node, name string) int {
	_, shows := n.(Shower)
	switch {
	case n.Key() == name:
		return 0
	case shows:
		return 1
	}
	return 2
}

func (t *Tree) Status(head Node, detail runstatus.Detail) *runstatus.Status {
	s := &runstatus.Status{Reasons: reasons(t.ProblemsBelow(head)), Open: runstatus.Target{Action: "show-app"}}
	for _, why := range s.Reasons {
		if why.Setup {
			s.Setup, s.Open.Action = s.Setup+1, "show-setup"
		}
	}
	t.walk([]Node{head}, func(n Node) bool {
		if !detail.Rows() {
			return false
		}
		shown := t.shows(n)
		s.Entries, s.Remotes = append(s.Entries, shown.Entries...), append(s.Remotes, shown.Remotes...)
		s.PendingAcknowledgements += shown.PendingAcknowledgements
		if u, ok := n.(Updater); ok && s.Updated == nil {
			s.Updated = u.Updated()
		}
		return true
	})
	switch {
	case detail == runstatus.DetailMinimum:
		s.Nodes = []runstatus.Node{t.node(head)}
	case detail.Nodes():
		s.Nodes = t.nodes(head)
	}
	settle(s)
	st := t.StatusOf(head)
	s.Health, s.Busy, s.Paused = st.Health, !st.Idling, t.verdict(head).Off
	return s
}

func (t *Tree) nodes(head Node) []runstatus.Node {
	var out []runstatus.Node
	t.walk([]Node{head}, func(n Node) bool {
		out = append(out, t.node(n))
		return true
	})
	return out
}

func (t *Tree) node(n Node) runstatus.Node {
	_, userDefined := n.(UserDefined)
	st, v := t.StatusOf(n), t.verdict(n)
	node := runstatus.Node{Key: n.Key(), Name: n.Name(), Health: st.Health, Status: st, Held: !v.Idling, Notifies: notifies(n),
		UserDefined: userDefined, Target: problem.TargetOf(n), ProblemsBelow: reasons(t.problemsOf(t.judge(n).up[1:], nil))}
	for _, p := range v.Problems {
		p.On = n
		node.Problems = append(node.Problems, reason(p))
	}
	for _, p := range t.unmet(t.below(n)) {
		node.Unmet = append(node.Unmet, p.On.(Node).Key())
	}
	for _, b := range t.below(n) {
		node.Below = append(node.Below, b.Key())
	}
	return node
}

func reason(p problem.Problem) runstatus.Reason {
	r := p.Reason()
	if n, ok := p.On.(Node); ok {
		r.Node = n.Key()
	}
	return r
}

func reasons(ps []problem.Problem) []runstatus.Reason {
	out := []runstatus.Reason{}
	for _, p := range ps {
		out = append(out, reason(p))
	}
	return out
}

func notifies(n Node) bool {
	t, ok := n.(Notifier)
	return !ok || t.Notifies()
}

func settle(s *runstatus.Status) {
	slices.SortFunc(s.Entries, func(a, b runstatus.Entry) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Remote, b.Remote), cmp.Compare(a.Name, b.Name))
	})
	if s.Entries == nil {
		s.Entries = []runstatus.Entry{}
	}
	s.SchemaVersion = runstatus.SchemaVersion
}

func rank(e runstatus.Entry) int {
	switch {
	case e.Running:
		return 0
	case e.Health == runstatus.HealthError, e.Health == runstatus.HealthAttention:
		return 1
	}
	return 2
}

func Health(reasons []runstatus.Reason, on bool) runstatus.Health {
	if w := Worst(reasons); w != nil {
		return w.Health
	}
	if on {
		return runstatus.HealthOK
	}
	return runstatus.HealthNone
}

func Worst(reasons []runstatus.Reason) *runstatus.Reason {
	for i, why := range reasons {
		if why.Health == runstatus.HealthError {
			return &reasons[i]
		}
	}
	if len(reasons) > 0 {
		return &reasons[0]
	}
	return nil
}
