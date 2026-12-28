package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"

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
				visit(edgesOf(e.to), by)
			}
		}
	}
	visit(heads, nil)
	return out
}

func needsBelow(n statustree.Node) []need { return needsOf(edgesOf(n)) }

func hasBelow(n statustree.Node, needed line) bool {
	of, tended := n.(thing)
	return tended && slices.ContainsFunc(of.tendedBy().goesTo(), func(l line) bool { return l == needed || hasBelow(l.to, needed) })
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

func unmetWhats(unmet []problem.Problem) []said.Text {
	var out []said.Text
	for _, p := range unmet {
		out = append(out, p.What)
	}
	return out
}
