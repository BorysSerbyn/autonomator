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
func (*appNode) Target() runstatus.Target    { return runstatus.Target{Action: "show-app"} }
func (*appNode) Below() []statustree.Node    { return nil }
func (*appNode) Kind() runstatus.Kind        { return runstatus.KindCore }
func (*appNode) Notifies() bool              { return false }
func (*appNode) Problems() []problem.Problem { return nil }

func setupProblem(what, fix said.Text, severity problem.Severity) problem.Problem {
	return problem.Problem{What: what, Fix: fix, Severity: severity, Setup: true, Opens: runstatus.Target{Action: "show-setup"}}
}
