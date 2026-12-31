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

func (*automation) seesToItsNeeds() bool { return true }

func (n *automation) Named() said.Text { return said.T("the automation " + n.name) }

func whatItReliesOn(d automations.Definition) (on Dependencies) {
	for _, name := range d.ReliesOn {
		on.Add(automationKey+name, false)
	}
	return on
}

func inACircle(name string, circles *[][]string) *problem.Problem {
	if circles == nil || len(*circles) == 0 {
		return nil
	}
	first := (*circles)[0]
	through := first[:len(first)-1]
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
			return inACircle(d.Name(), &[][]string{back}).Err()
		}
	}
	return nil
}

type automationOffer struct {
	notReady *problem.Problem
	lacks    *LacksAProvider
}

func lacksAProvider(is automationSet, on itsProvider) *LacksAProvider {
	if on.none == nil || len(is.def.providers()) == 0 || !is.enabled && !is.neverTrusted {
		return nil
	}
	out := &LacksAProvider{Name: is.def.Name()}
	for _, p := range is.def.providers() {
		out.Accepts = append(out.Accepts, p.Name)
	}
	return out
}

func (is automationOffer) whatItLacks() *LacksAProvider { return is.lacks }

func whatIsntReady(offered []any) (out []problem.Problem) {
	for _, o := range offered {
		if is, ok := o.(automationOffer); ok && is.notReady != nil {
			out = append(out, *is.notReady)
		}
	}
	return out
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
