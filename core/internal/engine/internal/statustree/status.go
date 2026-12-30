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

type Stop struct {
	problem.Problem
	Of     *Status
	Trust  bool
	Relied bool
	Paused bool
}

type Stops []Stop

func WhatStops(heads ...*Status) Stops {
	type reached struct {
		key               string
		relied, spokenFor bool
	}
	var stops Stops
	seen := map[reached]bool{}
	var visit func(ss []*Status, relied, spokenFor bool)
	visit = func(ss []*Status, relied, spokenFor bool) {
		for _, s := range ss {
			relied := relied || s.Runs != nil
			at := reached{s.Of.Key(), relied, spokenFor}
			if seen[at] {
				continue
			}
			seen[at] = true
			if s.Runs != nil && s.Runs.HoldsBack != nil && !spokenFor {
				stops = append(stops, Stop{*s.Runs.HoldsBack, s, false, true, s.Paused})
			}
			speaks := spokenFor
			for _, p := range s.Problems {
				if s.Untrusted && p.Setup {
					stops = append(stops, Stop{p, s, true, relied, false})
				} else if !spokenFor && (p.Blocks || relied && p.Severity == problem.Error) {
					stops = append(stops, Stop{p, s, false, relied, s.Paused && s.Runs == nil && p.Blocks})
					speaks = speaks || p.Blocks
				}
			}
			visit(s.Below, relied, speaks)
		}
	}
	visit(heads, false, false)
	return stops
}

func (ss Stops) Untrusted() []problem.Problem {
	return ss.That(func(s Stop) bool { return s.Trust })
}

func (ss Stops) OnceTrusted() []problem.Problem {
	return ss.That(func(s Stop) bool { return !s.Trust })
}

func (ss Stops) OnceAllOn() []problem.Problem {
	paused := ss.That(func(s Stop) bool { return s.Paused })
	return slices.DeleteFunc(ss.OnceTrusted(), func(p problem.Problem) bool {
		return slices.ContainsFunc(paused, func(o problem.Problem) bool { return o.What.String() == p.What.String() })
	})
}

func (ss Stops) Said() (whats []said.Text) {
	for _, p := range ss.That(func(Stop) bool { return true }) {
		whats = append(whats, p.What)
	}
	return whats
}

func (ss Stops) That(which func(Stop) bool) (ps []problem.Problem) {
	for _, s := range ss {
		if which(s) {
			ps = append(ps, s.Problem)
		}
	}
	return problem.EachOnce(ps)
}

func Paused(heads ...*Status) (names, keys []string) {
	walk(heads, func(s *Status) bool {
		if s.Paused {
			names, keys = append(names, s.Of.Name()), append(keys, s.Of.Key())
		}
		return true
	})
	return names, keys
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
