package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type appNode struct {
	tending
	boot    []part
	desired desiredGraph
	exists  *existing.List
	decider *Controller
	told    subscribedTo
	running hasBegun
}

const thatItBegan = "that it began"

type hasBegun struct{ value[bool] }

func (*hasBegun) name() string { return thatItBegan }

func (n *appNode) begun() bool { return n.running.Load() != nil }

type part struct {
	name string
	made func() thing
}

func partsOf(each ...func() thing) (parts []part) {
	for _, made := range each {
		parts = append(parts, part{made().Key(), made})
	}
	return parts
}

var (
	bootGraph     []part
	theDataFolder part
)

func (g *graph) theApp() *appNode { return known(g, &appNode{}) }

func (*appNode) Name() string                { return "" }
func (*appNode) Key() string                 { return "core" }
func (*appNode) Verdict() statustree.Verdict { return statustree.JudgesNothing }

func (n *appNode) Implies() (says desired.Says) {
	for _, p := range n.boot {
		says.Implies = append(says.Implies, p.name)
	}
	return says
}

func (n *appNode) Elements() []runstatus.Element {
	es := n.tending.Elements()
	for i := range es {
		if es[i].Name != n.decider.Name() {
			continue
		}
		for _, x := range n.exists.All() {
			if _, implies := x.(implying); implies && x != statustree.Node(n) {
				es[i].WokenBy.Answers = append(es[i].WokenBy.Answers, x.Key())
			}
		}
	}
	return es
}

func setupProblem(what, fix said.Text, severity problem.Severity) problem.Problem {
	return problem.Problem{What: what, Fix: fix, Severity: severity, Setup: true, Opens: runstatus.Target{Action: "show-setup"}}
}
