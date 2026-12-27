package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

const whatShouldExist = "what should exist"

type desiredGraph struct{ value[desired.Graph] }

func (*desiredGraph) name() string { return whatShouldExist }

type implying interface {
	statustree.Node
	Implies() []string
}

type needing interface {
	statustree.Node
	needs() Dependencies
}

type hearsMore interface {
	statustree.Node
	hearsFrom() []string
}

func saidBy(n statustree.Node) (says desired.Says) {
	if of, implies := n.(implying); implies {
		says.Implies = of.Implies()
	}
	if of, needs := n.(needing); needs {
		for _, d := range of.needs() {
			says.Implies, says.Lines = append(says.Implies, d.To), append(says.Lines, d)
		}
	}
	if of, hears := n.(hearsMore); hears {
		for _, name := range of.hearsFrom() {
			says.Lines = append(says.Lines, desired.Line{To: name})
		}
	}
	return says
}

func holdsItself(n statustree.Node) bool {
	of, implies := n.(implying)
	return implies && slices.Contains(of.Implies(), n.Key())
}

func (n *appNode) saysAnew(part string) bool {
	x := n.exists.At(part)
	if x == nil {
		return false
	}
	was, should := n.desired.Load().Of(part)
	return !was.Same(saidBy(x)) || !should && holdsItself(x)
}

func keepWhatShouldExist(_ context.Context, a *App, _ tryAgain) (ownChange[*appNode], error) {
	return func(n *appNode) error {
		said := map[string]desired.Says{}
		for _, x := range n.exists.All() {
			said[x.Key()] = saidBy(x)
		}
		was := n.desired.Load()
		is := was.OnceTheySay(said)
		if changed := is.Since(*was); changed != "" && !a.graph.gathering.Load() {
			logf("what should exist changed: %s", changed)
		}
		return n.desired.holds(is)
	}, nil
}
