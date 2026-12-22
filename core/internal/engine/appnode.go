package engine

import (
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type appNode struct{}

func (g *graph) top() *appNode {
	n, _ := known(g, &appNode{})
	return n
}

func (*appNode) Name() string                { return "" }
func (*appNode) Below() []statustree.Node    { return nil }
func (*appNode) Key() string                 { return "core" }
func (*appNode) Notifies() bool              { return false }
func (*appNode) Verdict() statustree.Verdict { return statustree.Verdict{} }

func setupProblem(what, fix said.Text, severity problem.Severity) problem.Problem {
	return problem.Problem{What: what, Fix: fix, Severity: severity, Setup: true, Opens: runstatus.Target{Action: "show-setup"}}
}
