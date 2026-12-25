package statustree

import (
	"cmp"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Shower interface {
	Shows(t *Tree) []runstatus.Entry
}

type Sayer interface {
	Says(t *Tree) said.Text
}

type Tree struct {
	now      time.Time
	asked    map[Node]answer
	combined map[Node][]problem.Problem
	shown    map[Node][]runstatus.Entry
	under    map[Node][]Node
	worked   map[Node]*worked
}

type worked struct {
	runstatus.NodeStatus
	up          []Node
	worst       int
	automations automations
	working     bool
}

type automations int

const (
	noAutomations automations = iota
	allOff
	someOn
)

func NewTree(now time.Time) *Tree {
	return &Tree{now: now, asked: map[Node]answer{}, combined: map[Node][]problem.Problem{}, shown: map[Node][]runstatus.Entry{},
		under: map[Node][]Node{}, worked: map[Node]*worked{}}
}

func (t *Tree) below(n Node) []Node {
	ns, ok := t.under[n]
	if !ok {
		ns = n.Below()
		t.under[n] = ns
	}
	return ns
}

func (t *Tree) verdict(n Node) answer {
	v, ok := t.asked[n]
	if !ok {
		v = ask(n)
		v.Problems = append(slices.Clone(v.Problems), t.Combined(n)...)
		if v.Off {
			slices.SortStableFunc(v.Problems, passedUpFirst)
		}
		t.asked[n] = v
	}
	return v
}

func passedUpFirst(a, b problem.Problem) int {
	switch {
	case a.PassesPause == b.PassesPause:
		return 0
	case a.PassesPause:
		return -1
	}
	return 1
}

func (t *Tree) work(n Node) *worked {
	if w, ok := t.worked[n]; ok {
		if w.working {
			return &worked{NodeStatus: runstatus.NodeStatus{Idling: true}}
		}
		return w
	}
	w := &worked{working: true}
	t.worked[n] = w
	v := t.verdict(n)
	own, passesBelow := t.passed(n)
	_, runs := n.(RunNode)
	w.up, w.Idling, w.worst = []Node{n}, v.Idling, worst(own)
	switch {
	case runs && v.Off:
		w.automations = allOff
	case runs:
		w.automations = someOn
	}
	passesBelow = passesBelow && problem.Blocking(own) == nil
	for _, b := range t.below(n) {
		below := t.work(b)
		w.Idling = w.Idling && below.Idling
		if !runs {
			w.automations = max(w.automations, below.automations)
		}
		if passesBelow {
			w.worst = max(w.worst, below.worst)
			for _, m := range below.up {
				if !slices.Contains(w.up, m) {
					w.up = append(w.up, m)
				}
			}
		}
	}
	w.working = false
	w.Health = health(w.worst, w.automations)
	if j := judgementOf(n); j != nil {
		w.NodeStatus, w.automations = j.Status, someOn
		if j.Status.Health == runstatus.HealthNone {
			w.automations = allOff
		}
	}
	return w
}

func (t *Tree) passed(n Node) ([]problem.Problem, bool) {
	if j := judgementOf(n); j != nil {
		return j.Passes, true
	}
	return t.verdict(n).passed()
}

func health(worst int, as automations) runstatus.Health {
	switch {
	case worst == 2:
		return runstatus.HealthError
	case worst == 1:
		return runstatus.HealthAttention
	case as == allOff:
		return runstatus.HealthNone
	}
	return runstatus.HealthOK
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

func (t *Tree) StatusOf(n Node) runstatus.NodeStatus { return t.work(n).NodeStatus }

func (t *Tree) offerers(n Node) []Node {
	asked := t.below(n)
	if c, consults := n.(Consulter); consults {
		asked = slices.Concat(asked, c.Consults())
	}
	return slices.DeleteFunc(slices.Clone(asked), func(b Node) bool { _, offers := b.(Offerer); return !offers })
}

func (t *Tree) Offered(n Node) []any {
	var out []any
	for _, b := range t.offerers(n) {
		if !Ready(b) {
			continue
		}
		if offer := b.(Offerer).Offers(); offer != nil {
			out = append(out, offer)
		}
	}
	return out
}

func (t *Tree) unread(n Node) bool {
	_, combines := n.(Combiner)
	return !Ready(n) || combines && slices.ContainsFunc(t.offerers(n), func(b Node) bool { return !Ready(b) })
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

func (t *Tree) shows(n Node) []runstatus.Entry {
	s, ok := t.shown[n]
	if sh, shows := n.(Shower); !ok && shows {
		s = sh.Shows(t)
		t.shown[n] = s
	}
	return s
}

func (t *Tree) Now() time.Time { return t.now }

func (t *Tree) Shown(n Node) []runstatus.Entry { return t.shows(n) }

func (t *Tree) Reaching(heads ...Node) []problem.Problem {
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
				add(t.work(b).up...)
			}
		}
	}
	return t.problemsOf(nodes, heads)
}

func (t *Tree) PassedUp(n Node) []problem.Problem { return t.problemsOf(t.work(n).up, nil) }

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

func (t *Tree) Snapshot(head Node, gathering bool) *runstatus.Snapshot {
	s := &runstatus.Snapshot{Status: runstatus.Status{SchemaVersion: runstatus.SchemaVersion}, Held: map[string]bool{}}
	t.walk([]Node{head}, func(n Node) bool {
		s.Nodes = append(s.Nodes, t.Describe(n))
		if gathering || !t.verdict(n).Idling || t.unread(n) {
			s.Held[n.Key()] = true
		}
		s.Rows = append(s.Rows, t.shows(n)...)
		return true
	})
	return s
}

func (t *Tree) Describe(n Node) runstatus.Node {
	_, userDefined := n.(UserDefined)
	st, v := t.StatusOf(n), t.verdict(n)
	node := runstatus.Node{Key: n.Key(), Name: n.Name(), Status: st,
		UserDefined: userDefined, Target: problem.TargetOf(n), JudgesItself: !v.nothing, ProblemsBelow: reasons(t.problemsOf(t.work(n).up[1:], nil))}
	if sayer, ok := n.(Sayer); ok {
		node.Says = sayer.Says(t)
	}
	if tended, ok := n.(Tended); ok {
		node.TendedBy = tended.Elements()
	}
	for _, p := range v.Problems {
		p.On = n
		node.Problems = append(node.Problems, reason(p))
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
