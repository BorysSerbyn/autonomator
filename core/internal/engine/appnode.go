package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type appNode struct {
	elements
	g      *graph
	parts  []statustree.Node
	exists existing.List
	maker  *Hook
}

func (*appNode) Name() string                { return "" }
func (*appNode) Below() []statustree.Node    { return nil }
func (*appNode) Key() string                 { return "core" }
func (*appNode) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func (n *appNode) Implies() []statustree.Node {
	return slices.DeleteFunc(slices.Clone(n.parts), func(p statustree.Node) bool {
		_, aStream := p.(*appStream)
		return aStream && n.g.dataFolder().onDisk().things[Streams.Name()][p.Name()] != ""
	})
}

func (n *appNode) Elements() []runstatus.Element {
	es := n.elements.Elements()
	for i := range es {
		if es[i].Name != n.maker.Name {
			continue
		}
		for _, x := range n.exists.All() {
			if _, asked := x.(existing.Implying); asked && x != statustree.Node(n) {
				es[i].WokenBy.Answers = append(es[i].WokenBy.Answers, x.Key())
			}
		}
	}
	return es
}

func makeWhatShouldExist(_ context.Context, a *App, _ dispatch.Due) (ownChange[*appNode], error) {
	if g := a.graph; g.node.exists.Matches(g.node) {
		return nil, nil
	}
	return func(n *appNode) (bool, error) {
		made, dropped := n.exists.Match(n, a.graph.join)
		return len(made)+len(dropped) > 0, nil
	}, nil
}

func setupProblem(what, fix said.Text, severity problem.Severity) problem.Problem {
	return problem.Problem{What: what, Fix: fix, Severity: severity, Setup: true, Opens: runstatus.Target{Action: "show-setup"}}
}
