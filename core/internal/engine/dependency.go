package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type Dependency interface {
	statustree.Node
	called() string
}

type runs interface {
	Dependency
	heldBack() error
}

type Named interface{ Named() said.Text }

func who(d Named) said.Text {
	if d == nil {
		return said.T("it")
	}
	return d.Named()
}

type Dependencies []desired.Line

func (ds *Dependencies) Add(name string, off bool) {
	*ds = append(*ds, desired.Line{To: name, Off: off})
}

type needing interface {
	statustree.Node
	needs() Dependencies
}

func edgesOf(n statustree.Node) (es []edge) {
	of, tended := n.(thing)
	if !tended {
		return nil
	}
	for _, l := range of.tendedBy().goesTo() {
		if to, needed := l.to.(Dependency); needed {
			es = append(es, edge{to, l.off})
		}
	}
	return es
}

func edgesTo(n statustree.Node, needed Dependencies) []edge {
	return slices.DeleteFunc(edgesOf(n), func(e edge) bool {
		return !slices.Contains(needed, desired.Line{To: e.to.Key(), Off: e.off})
	})
}

type need struct {
	edge
	users []Named
}

func needsOf(heads []edge) []need {
	return needsAlong(heads, func(e edge) []edge { return edgesOf(e.to) })
}

func needsAlong(heads []edge, needs func(edge) []edge) []need {
	var out []need
	at := map[edge]int{}
	var visit func(es []edge, by Named)
	visit = func(es []edge, by Named) {
		for _, e := range es {
			i, seen := at[e]
			if !seen {
				i, at[e] = len(out), len(out)
				out = append(out, need{edge: e})
			}
			if !slices.Contains(out[i].users, by) {
				out[i].users = append(out[i].users, by)
			}
			if !seen {
				by, _ := e.to.(Named)
				visit(needs(e), by)
			}
		}
	}
	visit(heads, nil)
	return out
}

func needsBelow(n statustree.Node) []need { return needsOf(edgesOf(n)) }

func itsOwnNeeds(n statustree.Node) []need {
	return needsAlong(edgesOf(n), func(e edge) []edge {
		if _, runs := e.to.(runs); runs {
			return nil
		}
		return edgesOf(e.to)
	})
}

func hasBelow(n statustree.Node, needed line) bool {
	of, tended := n.(thing)
	return tended && slices.ContainsFunc(of.tendedBy().goesTo(), func(l line) bool {
		_, runs := l.to.(runs)
		return l == needed || !runs && hasBelow(l.to, needed)
	})
}

func blocks(d Dependency, p problem.Problem) problem.Problem {
	p.On, p.What, p.Blocks = d, said.T("the "+d.called()+" "+d.Name()+" ", p.What), true
	return p
}

func blocking(n statustree.Node) *problem.Problem {
	p := problem.Blocking(verdictNow(n).Problems)
	if p != nil {
		p.On = n
	}
	return p
}

func whatStops(ns []need) (Dependency, *problem.Problem) {
	for _, n := range slices.Backward(ns) {
		if p := blocking(n.to); p != nil {
			return n.to, p
		}
	}
	return nil, nil
}

type unmetError struct {
	problem.Problem
	stoppedBy Dependency
}

func (e unmetError) Error() string { return e.Err().Error() }

type noSupply struct {
	name, why string
	fix       said.Text
	quiet     bool
}

func (o noSupply) said(what string) problem.Problem {
	return problem.Problem{What: said.T(what + o.why), Fix: o.fix, Severity: problem.Error, Quiet: o.quiet}
}

func whatHoldsBack(below []*statustree.Status) []problem.Problem {
	red, off := statustree.WhatRunsBelow(below...)
	for _, s := range below {
		if !slices.Contains(off, s) {
			off = append(off, s)
		}
	}
	for _, o := range statustree.Offered(off) {
		if from, is := o.(noSupply); is {
			red = append(red, from.said(from.name+" "))
		}
	}
	return red
}

func whatStopsAbove(below []*statustree.Status) (stops []problem.Problem) {
	for _, s := range statustree.Unmet(below...) {
		stops = append(stops, *s.Blocking())
	}
	return append(stops, whatHoldsBack(below)...)
}

func whatStopsOnceTrusted(below []*statustree.Status) (stops []problem.Problem) {
	settled := statustree.Untrusted(below...)
	is := func(p problem.Problem) func(problem.Problem) bool {
		return func(o problem.Problem) bool { return o.On == p.On && o.What.String() == p.What.String() }
	}
	for _, p := range append(statustree.UnmetOnceTrusted(below...), whatHoldsBack(below)...) {
		if !slices.ContainsFunc(settled, is(p)) && !slices.ContainsFunc(stops, is(p)) {
			stops = append(stops, p)
		}
	}
	return stops
}

func unmetWhats(below []*statustree.Status) []said.Text {
	var out []said.Text
	for _, p := range whatStopsAbove(below) {
		out = append(out, p.What)
	}
	return out
}
