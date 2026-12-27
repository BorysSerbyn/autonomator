package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type appNode struct {
	tending
	parts      func() []statustree.Node
	exists     *existing.List
	maker      *Controller
	told       subscribedTo
	cameOrWent []string
}

var theAppsParts func(g *graph) []statustree.Node

func (g *graph) withTheApp(parts func(g *graph) []statustree.Node) *graph {
	n := &appNode{parts: func() []statustree.Node { return parts(g) }}
	n.exists = existing.Only(n)
	g.exists = n.exists
	g.join(n)
	return g
}

func (g *graph) answersAnew(part string) bool {
	n := g.exists.At(part)
	return n != nil && g.exists.AnswersAnew(n)
}

func (g *graph) theApp() *appNode { return known(g, &appNode{}) }

func (*appNode) Name() string                 { return "" }
func (*appNode) Below() []statustree.Node     { return nil }
func (*appNode) Key() string                  { return "core" }
func (*appNode) Verdict() statustree.Verdict  { return statustree.JudgesNothing }
func (n *appNode) Implies() []statustree.Node { return n.parts() }

func (n *appNode) Elements() []runstatus.Element {
	es := n.tending.Elements()
	for i := range es {
		if es[i].Name != n.maker.Name() {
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

func makeWhatShouldExist(_ context.Context, a *App, _ tryAgain) (ownChange[*appNode], error) {
	if a.graph.exists.Match() {
		return nil, nil
	}
	return func(n *appNode) (bool, error) {
		was := n.exists.All()
		changed, moved := n.exists.MakeMatch(a.graph.join)
		n.cameOrWent = nil
		for _, x := range was {
			if n.exists.At(x.Key()) != x {
				n.cameOrWent = append(n.cameOrWent, x.Key())
			}
		}
		for _, x := range n.exists.All() {
			if !slices.Contains(was, x) {
				n.cameOrWent = append(n.cameOrWent, x.Key())
			}
		}
		if changed != "" && !a.graph.gathering.Load() {
			logf("what should exist changed: %s", changed)
		}
		return moved, nil
	}, nil
}

func setupProblem(what, fix said.Text, severity problem.Severity) problem.Problem {
	return problem.Problem{What: what, Fix: fix, Severity: severity, Setup: true, Opens: runstatus.Target{Action: "show-setup"}}
}
