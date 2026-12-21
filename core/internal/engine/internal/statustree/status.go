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
	asked    map[Node][]problem.Problem
	combined map[Node][]problem.Problem
	shown    map[Node]runstatus.Status
	under    map[Node][]Node
}

func NewTree(now time.Time) *Tree {
	return &Tree{now: now, asked: map[Node][]problem.Problem{}, combined: map[Node][]problem.Problem{}, shown: map[Node]runstatus.Status{}, under: map[Node][]Node{}}
}

func (t *Tree) below(n Node) []Node {
	ns, ok := t.under[n]
	if !ok {
		ns = n.Below()
		t.under[n] = ns
	}
	return ns
}

func (t *Tree) problems(n Node) []problem.Problem {
	ps, ok := t.asked[n]
	if !ok {
		ps = append(n.Problems(), t.Combined(n)...)
		t.asked[n] = ps
	}
	return ps
}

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
	return t.from(heads, true)
}

func (t *Tree) PassedUp(n Node) []problem.Problem { return t.from([]Node{n}, false) }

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
	s := &runstatus.Status{Reasons: problem.Reasons(t.from([]Node{head}, true)), Open: runstatus.Target{Action: "show-app"}}
	for _, why := range s.Reasons {
		if why.Setup {
			s.Setup, s.Open.Action = s.Setup+1, "show-setup"
		}
	}
	t.walk([]Node{head}, func(n Node) bool {
		shown := t.shows(n)
		s.Entries, s.Remotes = append(s.Entries, shown.Entries...), append(s.Remotes, shown.Remotes...)
		s.PendingAcknowledgements += shown.PendingAcknowledgements
		if u, ok := n.(Updater); ok && s.Updated == nil {
			s.Updated = u.Updated()
		}
		return true
	})
	if detail.Nodes() {
		s.Nodes = t.nodes(head)
	}
	settle(s)
	s.Health = t.health(head)
	if p, ok := head.(Passer); ok && !p.On() {
		s.Paused = true
	}
	return s
}

func (t *Tree) health(n Node) runstatus.Health {
	return Health(problem.Reasons(t.PassedUp(n)), t.on(n))
}

func (t *Tree) on(n Node) bool {
	if p, ok := n.(Passer); ok {
		return p.On()
	}
	shows, enabled := false, false
	t.walk([]Node{n}, func(below Node) bool {
		if _, ok := below.(Shower); ok {
			shows, enabled = true, enabled || slices.ContainsFunc(t.shows(below).Entries, func(e runstatus.Entry) bool { return e.Enabled })
		}
		return true
	})
	return enabled || !shows
}

func (t *Tree) nodes(head Node) []runstatus.Node {
	var out []runstatus.Node
	t.walk([]Node{head}, func(n Node) bool {
		_, userDefined := n.(UserDefined)
		node := runstatus.Node{Key: n.Key(), Name: n.Name(), Held: held(n), Notifies: notifies(n), UserDefined: userDefined, Target: problem.TargetOf(n)}
		own := t.problems(n)
		for _, p := range own {
			p.On = n
			node.Problems = append(node.Problems, p.Reason())
		}
		node.Health = t.health(n)
		for _, p := range t.unmet(t.below(n)) {
			node.Unmet = append(node.Unmet, p.On.(Node).Key())
		}
		for _, b := range t.below(n) {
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
