package engine

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/said"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type Dependency interface {
	statustree.Node
	called() string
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
		if standsOnItsOwn(e.to) {
			return nil
		}
		return edgesOf(e.to)
	})
}

func standsOnItsOwn(n statustree.Node) bool {
	of, tended := n.(thing)
	return tended && of.seesToItsNeeds()
}

func hasBelow(n statustree.Node, needed line) evaluating.Input[bool] {
	of, tended := n.(thing)
	if !tended {
		return evaluating.Fixed(false)
	}
	return isAny(evaluating.Each(&of.tendedBy().lines, func(along *pointers[line]) (each []evaluating.Input[bool]) {
		for _, l := range along.each() {
			if l == needed {
				return []evaluating.Input[bool]{evaluating.Fixed(true)}
			}
			if !standsOnItsOwn(l.to) {
				each = append(each, hasBelow(l.to, needed))
			}
		}
		return each
	}))
}

func isAny(of evaluating.Input[[]bool]) evaluating.Input[bool] {
	return evaluating.Of1(of, func(is []bool) bool { return slices.Contains(is, true) })
}

func unusable(d Dependency, p problem.Problem) problem.Problem {
	p.On, p.What, p.HidesBelow = d, said.T("the "+d.called()+" "+d.Name()+" ", p.What), true
	return p
}

func whatsOf(ps []problem.Problem) (whats []said.Text) {
	for _, p := range ps {
		whats = append(whats, p.What)
	}
	return whats
}
