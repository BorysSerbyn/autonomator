package problem

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

type Thing interface {
	Name() string
	Target() runstatus.Target
}

type Severity string

const (
	Error     Severity = "error"
	Attention Severity = "attention"
)

type Problem struct {
	On       Thing
	What     said.Text
	Fix      said.Text
	Severity Severity
	Setup    bool
}

func (p Problem) Err() error {
	if p.Fix.IsZero() {
		return &said.Error{Text: p.What}
	}
	return said.Errorf("%s: `%s`", p.What, p.Fix)
}

type Node struct {
	Thing    Thing
	Problems []Problem
	Below    []*Node
}

func (n *Node) Status() Severity {
	worst := Severity("")
	for _, p := range n.All() {
		if worst = worse(worst, p.Severity); worst == Error {
			break
		}
	}
	return worst
}

func worse(a, b Severity) Severity {
	if a == Error || b == Error {
		return Error
	}
	if a == Attention || b == Attention {
		return Attention
	}
	return ""
}

func (n *Node) All() []Problem {
	var out []Problem
	seen := map[*Node]bool{}
	var visit func(n *Node)
	visit = func(n *Node) {
		if seen[n] {
			return
		}
		seen[n] = true
		for _, p := range n.Problems {
			if !slices.ContainsFunc(out, func(o Problem) bool { return o.On == p.On && o.What.String() == p.What.String() }) {
				out = append(out, p)
			}
		}
		for _, b := range n.Below {
			visit(b)
		}
	}
	visit(n)
	return out
}

func (n *Node) Find(thing Thing) *Node {
	if n.Thing == thing {
		return n
	}
	for _, b := range n.Below {
		if found := b.Find(thing); found != nil {
			return found
		}
	}
	return nil
}

func Errors(ps []Problem) []Problem {
	var out []Problem
	for _, p := range ps {
		if p.Severity == Error {
			out = append(out, p)
		}
	}
	return out
}
