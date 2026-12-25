package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type Dependency interface {
	statustree.Node
	called() string
	outcome() runstatus.Outcome
	describe(a *App, r *DependencyFacts)
	claim(c *appsClaimed, off bool)
}

type appsClaimed struct {
	ID, By    string
	Use, Hold []string
}

func (c *appsClaimed) claim(name string, off bool) {
	if off {
		c.Hold = append(c.Hold, name)
	} else {
		c.Use = append(c.Use, name)
	}
}

func (c *appsClaimed) apps() []string { return append(slices.Clone(c.Use), c.Hold...) }

type met struct{}

func (met) claim(*appsClaimed, bool) {}

type Named interface{ Named() said.Text }

func who(d Named) said.Text {
	if d == nil {
		return said.T("it")
	}
	return d.Named()
}

type Dependencies []edge

func (ds *Dependencies) Add(d Dependency, off bool) { *ds = append(*ds, edge{d, off}) }

type need struct {
	edge
	users []Named
}

func needsOf(heads []edge) []need {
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
			if l, ok := e.to.(linked); ok && !seen {
				by, _ := e.to.(Named)
				visit(l.edges(), by)
			}
		}
	}
	visit(heads, nil)
	return out
}

func needsBelow(n statustree.Node) []need {
	if l, ok := n.(linked); ok {
		return needsOf(l.edges())
	}
	return nil
}

func blocks(d Dependency, p problem.Problem) problem.Problem {
	p.On, p.What, p.Blocks = d, said.T("the "+d.called()+" "+d.Name()+" ", p.What), true
	return p
}

func blocking(n statustree.Node) *problem.Problem {
	p := problem.Blocking(statustree.VerdictOf(n).Problems)
	if p != nil {
		p.On = n
	}
	return p
}

func origin(stops Dependency) Dependency {
	for _, n := range needsBelow(stops) {
		if n.to.outcome() == stops.outcome() && blocking(n.to) != nil {
			return origin(n.to)
		}
	}
	return stops
}

type unmetError struct {
	problem.Problem
	from    Dependency
	outcome runstatus.Outcome
}

func (e unmetError) Error() string { return e.Err().Error() }

func unmetWhats(unmet []problem.Problem) []said.Text {
	var out []said.Text
	for _, p := range unmet {
		out = append(out, p.What)
	}
	return out
}
