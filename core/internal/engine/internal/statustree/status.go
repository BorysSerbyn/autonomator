package statustree

import (
	"cmp"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Shower interface {
	Shows(now time.Time) runstatus.Status
}

type Tree struct {
	now   time.Time
	asked map[Node][]problem.Problem
	shown map[Node]runstatus.Status
}

func NewTree(now time.Time) *Tree {
	return &Tree{now: now, asked: map[Node][]problem.Problem{}, shown: map[Node]runstatus.Status{}}
}

func (t *Tree) problems(n Node) []problem.Problem {
	ps, ok := t.asked[n]
	if !ok {
		ps = n.Problems()
		t.asked[n] = ps
	}
	return ps
}

func (t *Tree) shows(n Node) runstatus.Status {
	s, ok := t.shown[n]
	if sh, shows := n.(Shower); !ok && shows {
		s = sh.Shows(t.now)
		t.shown[n] = s
	}
	return s
}

func Find(top Node, name string) Node {
	if name == "" {
		return top
	}
	var found Node
	walk([]Node{top}, func(n Node) bool {
		if found == nil && (n.Name() == name || n.Key() == name) {
			found = n
		}
		return found == nil
	})
	return found
}

func (t *Tree) Status(head Node, detail runstatus.Detail) *runstatus.Status {
	s := &runstatus.Status{Reasons: problem.Reasons(reading(t.problems).below(head)), Open: runstatus.Target{Action: "show-app"}}
	for _, why := range s.Reasons {
		if why.Setup {
			s.Setup, s.Open.Action = s.Setup+1, "show-setup"
		}
	}
	walk([]Node{head}, func(n Node) bool {
		shown := t.shows(n)
		s.Entries, s.Remotes = append(s.Entries, shown.Entries...), append(s.Remotes, shown.Remotes...)
		return true
	})
	if detail == runstatus.DetailAll {
		s.Nodes = t.nodes(head)
	}
	settle(s)
	return s
}

func (t *Tree) nodes(head Node) []runstatus.Node {
	var out []runstatus.Node
	walk([]Node{head}, func(n Node) bool {
		node := runstatus.Node{Key: n.Key(), Name: n.Name(), Held: held(n), Notifies: notifies(n), Target: n.Target()}
		for _, p := range t.problems(n) {
			p.On = n
			node.Problems = append(node.Problems, p.Reason())
		}
		node.Health = Health(node.Problems, true)
		for _, p := range reading(t.problems).unmet(n.Below()) {
			node.Unmet = append(node.Unmet, p.On.(Node).Key())
		}
		for _, b := range n.Below() {
			node.Below = append(node.Below, b.Key())
		}
		out = append(out, node)
		return true
	})
	return out
}

func held(n Node) bool {
	h, ok := n.(Holder)
	return ok && h.Held()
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
	s.Health = Health(s.Reasons, slices.ContainsFunc(s.Entries, func(e runstatus.Entry) bool { return e.Enabled }))
	s.Busy = slices.ContainsFunc(s.Entries, func(e runstatus.Entry) bool { return e.Running })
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
