package engine

import (
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/automations"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/prompts"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

func (*automation) called() string { return "automation" }

func (n *automation) Named() said.Text { return said.T("the automation " + n.name) }

func whatItReliesOn(d automations.Definition) (on Dependencies) {
	for _, name := range d.ReliesOn {
		on.Add(automationKey+name, false)
	}
	return on
}

func inACircle(name string, circles [][]string) *problem.Problem {
	if len(circles) == 0 {
		return nil
	}
	through := circles[0][:len(circles[0])-1]
	what := name + " relies on itself"
	if len(through) > 0 {
		what += ", through " + strings.ReplaceAll(strings.Join(through, ", then "), automationKey, "")
	}
	return &problem.Problem{What: said.T(what), Fix: said.T("take one of them out of `" + prompts.ReliesOnKey + "` in a file"), Severity: problem.Error}
}

func (a *App) checkCircle(d automations.Definition) error {
	of := automationKey + d.Name()
	for _, on := range whatItReliesOn(d) {
		if back := a.graph.theApp().desired.Load().Way(on.To, of); back != nil {
			return inACircle(d.Name(), [][]string{back}).Err()
		}
	}
	return nil
}

func reliesOnPaused(name string, offered []any) (ps []problem.Problem) {
	for _, o := range offered {
		if p, paused := o.(pausedOffer); paused {
			ps = append(ps, problem.Problem{What: said.T(name + " relies on " + p.name + ", which is paused"), Fix: p.resume, Severity: problem.Error})
		}
	}
	return ps
}

type heldBack struct{ error }

func (n *automation) heldBack() error {
	if by := n.assess().heldBack; len(by) > 0 {
		return heldBack{said.Errorf("%s can't run until what it relies on is well: %s", n.name, said.TextOf(by[0].Err()))}
	}
	return nil
}

func (s *hookStore) inUse(g *graph, name string) error {
	n := g.automation(name)
	if n == nil {
		return nil
	}
	if by := namesOf(g.dependents().on(n), false); len(by) > 0 {
		return said.Errorf("%s is relied on by %s: change them first", name, strings.Join(by, ", "))
	}
	return nil
}

func (n *automation) needs() Dependencies {
	return slices.DeleteFunc(n.saysItNeeds(), func(l desired.Line) bool { return desired.IsInACircle(l, n.itsCircles()) })
}

func (n *automation) describedAbove(is *statustree.Status, its row[HookFacts]) *described {
	v := its.is
	if v == nil {
		rd := is.Shows.(automationShown).readiness(is)
		v = &HookFacts{Entry: rd.entry(), Node: is.Describe(), Called: n.called(), Tools: []string{}, BuiltinTools: []string{}, Trusted: len(rd.untrusted) == 0, Dependencies: []DependencyFacts{}}
	}
	return &described{of: n, is: DependencyFacts{Name: n.name, Called: n.called(), Automation: v}}
}
