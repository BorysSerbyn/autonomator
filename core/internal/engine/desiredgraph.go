package engine

import (
	"context"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

const whatShouldExist = "what should exist"

type desiredGraph struct{ namedValue[desired.Graph] }

func (*desiredGraph) name() string { return whatShouldExist }

type implying interface {
	statustree.Node
	Implies() desired.Says
}

func saidBy(n statustree.Node) desired.Says {
	var says desired.Says
	if of, implies := n.(implying); implies {
		says = of.Implies()
	}
	if of, may := n.(rightBelowTheApp); may && of.belowTheApp() != notRightBelow {
		says = says.RightBelowTheApp(int(of.belowTheApp()), n.Key())
	}
	return says
}

type decidesForOthers interface{ decidesWhatOthersSay() }

const whatsAskedToExist = "what's asked to exist"

func (g *graph) asksToExist(x statustree.Node, by string) {
	g.state.Listens(x, func() {
		if g.theApp().saysAnew(x) {
			g.state.Moved(partOf(theAppsKey, whatsAskedToExist))
		}
	}, by)
}

func (n *appNode) saysAnew(x statustree.Node) bool {
	if _, decides := x.(decidesForOthers); decides || x == statustree.Node(n) {
		return slices.ContainsFunc(n.exists.All(), n.saysOther)
	}
	return n.exists.At(x.Key()) == x && n.saysOther(x)
}

func (n *appNode) saysOther(x statustree.Node) bool {
	was, _ := n.desired.Load().Of(x.Key())
	return !was.Same(saidBy(x))
}

func (n *appNode) shouldExist(x statustree.Node) bool {
	_, should := n.desired.Load().Of(x.Key())
	return should && n.exists.At(x.Key()) == x
}

func (n *appNode) decided() desired.Graph {
	said := map[string]desired.Says{}
	for _, x := range n.exists.All() {
		said[x.Key()] = saidBy(x)
	}
	return n.desired.Load().OnceTheySay(said)
}

func keepWhatShouldExist(_ context.Context, a *App, _ tryAgain) (ownChange[*appNode], error) {
	if app := a.graph.theApp(); !slices.ContainsFunc(app.exists.All(), app.saysOther) {
		return nil, nil
	}
	return func(n *appNode) error {
		is := n.decided()
		if changed := is.Since(*n.desired.Load()); changed != "" && n.begun() {
			logf("what should exist changed: %s", changed)
		}
		return n.desired.holds(is)
	}, nil
}
