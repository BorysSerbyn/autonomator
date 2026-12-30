package statustree

import (
	"cmp"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func walk(heads []*Status, visit func(s *Status) (below bool)) {
	seen := map[string]bool{}
	var down func(ss []*Status)
	down = func(ss []*Status) {
		for _, s := range ss {
			if key := s.Of.Key(); !seen[key] {
				seen[key] = true
				if visit(s) {
					down(s.Below)
				}
			}
		}
	}
	down(heads)
}

func problemsOf(nodes, showingAll []*Status) []problem.Problem {
	var out []problem.Problem
	for _, s := range nodes {
		ps, _ := s.passed()
		if slices.Contains(showingAll, s) {
			ps = s.Problems
		}
		for _, p := range ps {
			p.On = s.Of
			out = append(out, p)
		}
	}
	return out
}

func Reaching(heads ...*Status) []problem.Problem {
	var nodes []*Status
	seen := map[string]bool{}
	for _, h := range heads {
		nodes = addTo(nodes, seen, h)
		if problem.Blocking(h.Problems) == nil {
			for _, b := range h.Below {
				nodes = addTo(nodes, seen, b.up...)
			}
		}
	}
	return problemsOf(nodes, heads)
}

func (s *Status) PassedUp() []problem.Problem { return problemsOf(s.up, nil) }

func Unmet(heads ...*Status) []*Status {
	var out []*Status
	walk(heads, func(s *Status) bool {
		if s.Runs != nil {
			return false
		}
		if s.Blocking() == nil {
			return true
		}
		out = append(out, s)
		return false
	})
	return out
}

func WhatRunsBelow(heads ...*Status) (red []problem.Problem, off []*Status) {
	var up []*Status
	seen := map[string]bool{}
	walk(heads, func(s *Status) bool {
		if s.Runs == nil {
			return false
		}
		up = addTo(up, seen, s.up...)
		if s.off() {
			off = append(off, s)
		}
		return s.off()
	})
	return problem.Errors(problemsOf(up, nil)), off
}

func (s *Status) Blocking() *problem.Problem { return problem.Blocking(s.Problems) }

func (s *Status) needsTrust(p problem.Problem) bool { return s.Untrusted && p.Setup }

func Untrusted(heads ...*Status) []problem.Problem {
	var out []problem.Problem
	walk(heads, func(s *Status) bool {
		if i := slices.IndexFunc(s.Problems, s.needsTrust); i >= 0 {
			out = append(out, s.Problems[i])
		}
		return true
	})
	return out
}

func UnmetOnceTrusted(heads ...*Status) []problem.Problem {
	var out []problem.Problem
	walk(heads, func(s *Status) bool {
		if s.Runs != nil {
			return false
		}
		left := problem.Blocking(slices.DeleteFunc(slices.Clone(s.Problems), s.needsTrust))
		if left != nil {
			out = append(out, *left)
		}
		return left == nil
	})
	return out
}

func TakenIn(heads ...*Status) bool {
	all := true
	walk(heads, func(s *Status) bool {
		all = all && !s.NotTakenIn
		return all
	})
	return all
}

func Find(top *Status, name string) *Status {
	if name == "" {
		return top
	}
	var called []*Status
	walk([]*Status{top}, func(s *Status) bool {
		if s.Of.Key() == name || s.Of.Name() == name {
			called = append(called, s)
		}
		return true
	})
	if len(called) == 0 {
		return nil
	}
	return slices.MinFunc(called, func(a, b *Status) int {
		return cmp.Or(a.preference(name)-b.preference(name), cmp.Compare(a.Of.Key(), b.Of.Key()))
	})
}

func (s *Status) preference(name string) int {
	switch {
	case s.Of.Key() == name:
		return 0
	case s.Runs != nil:
		return 1
	}
	return 2
}

var notCheckedYet = said.T("Not checked yet")

func (s *Status) Snapshot(grey bool) *runstatus.Snapshot {
	out := &runstatus.Snapshot{Status: runstatus.Status{SchemaVersion: runstatus.SchemaVersion}, Held: map[string]bool{}, Silent: map[string]bool{}}
	walk([]*Status{s}, func(s *Status) bool {
		node := s.Describe()
		if grey {
			node = NotCheckedYet(node)
		}
		out.Nodes = append(out.Nodes, node)
		if grey || s.busy() || s.unchecked {
			out.Held[s.Of.Key()] = true
		}
		if _, only := s.Of.(OnlySpeaksUp); only && len(s.Problems) == 0 {
			out.Silent[s.Of.Key()] = true
		}
		if s.Row != nil {
			out.Rows = append(out.Rows, *s.Row)
		}
		return true
	})
	return out
}

func NotCheckedYet(node runstatus.Node) runstatus.Node {
	node.Status.Health, node.Says = runstatus.HealthNone, notCheckedYet
	return node
}

func (s *Status) Describe() runstatus.Node {
	_, userDefined := s.Of.(UserDefined)
	node := runstatus.Node{Key: s.Of.Key(), Name: s.Of.Name(), Status: s.is, UserDefined: userDefined, Target: s.Target,
		JudgesItself: !s.OnNothing, ProblemsBelow: reasons(problemsOf(s.up[1:], nil)), Says: s.Says, TendedBy: s.Elements}
	if !s.Checked() {
		node.Says = notCheckedYet
	}
	for _, p := range s.Problems {
		node.Problems = append(node.Problems, reason(p))
	}
	node.Below = slices.Grow(node.Below, len(s.Below))
	for _, b := range s.Below {
		node.Below = append(node.Below, b.Of.Key())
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
