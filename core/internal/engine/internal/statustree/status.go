package statustree

import (
	"cmp"
	"encoding/json"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Tree struct {
	Top       Node
	Entries   map[Node][]runstatus.Entry
	Remotes   map[Node]runstatus.Remote
	Waiting   int
	Gathering bool
}

func (t Tree) Status(head string, detail runstatus.Detail) *runstatus.Status {
	at := t.find(head)
	if at == nil {
		return nil
	}
	s := &runstatus.Status{Reasons: problem.Reasons(ProblemsBelow(at)), Open: runstatus.Target{Action: "show-app"}}
	for _, why := range s.Reasons {
		if why.Setup {
			s.Setup, s.Open.Action = s.Setup+1, "show-setup"
		}
	}
	walk([]Node{at}, func(n Node) bool {
		s.Entries = append(s.Entries, t.Entries[n]...)
		if r, ok := t.Remotes[n]; ok {
			s.Remotes = append(s.Remotes, r)
		}
		return true
	})
	if at == t.Top {
		s.PendingAcknowledgements = t.Waiting
	}
	if detail == runstatus.DetailAll {
		s.Nodes = t.nodes(at)
	}
	settle(s, time.Time{})
	return s
}

func (t Tree) find(name string) Node {
	if name == "" {
		return t.Top
	}
	var found Node
	walk([]Node{t.Top}, func(n Node) bool {
		if found == nil && (n.Name() == name || n.Key() == name) {
			found = n
		}
		return found == nil
	})
	return found
}

func (t Tree) nodes(head Node) []runstatus.Node {
	var out []runstatus.Node
	walk([]Node{head}, func(n Node) bool {
		node := runstatus.Node{Key: n.Key(), Name: n.Name(), Held: t.Gathering || held(n), Notifies: notifies(n), Target: n.Target()}
		for _, p := range n.Problems() {
			p.On = n
			node.Problems = append(node.Problems, p.Reason())
		}
		node.Health = Health(node.Problems, true)
		for _, p := range Unmet(n.Below()) {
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

func Next(was, s *runstatus.Status, now, validUntil time.Time) *runstatus.Status {
	if was == nil {
		was = &runstatus.Status{}
	}
	s.ValidUntil = was.ValidUntil
	settle(s, was.UpdatedAt)
	before, _ := json.Marshal(was)
	if after, _ := json.Marshal(s); string(before) != string(after) {
		s.UpdatedAt = now
	}
	s.ValidUntil = &validUntil
	return s
}

func settle(s *runstatus.Status, updated time.Time) {
	slices.SortFunc(s.Entries, func(a, b runstatus.Entry) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Remote, b.Remote), cmp.Compare(a.Name, b.Name))
	})
	if s.Entries == nil {
		s.Entries = []runstatus.Entry{}
	}
	s.SchemaVersion, s.UpdatedAt = runstatus.SchemaVersion, updated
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
