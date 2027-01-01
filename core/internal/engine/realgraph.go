package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type kindOfThing struct {
	prefix  string
	named   func(name string) thing
	comesTo string
	folder  func(Layout) string
	state   string
}

func whatComesTo(kind string) (prefixes []string) {
	for _, k := range kindsOfThings {
		if k.comesTo == kind {
			prefixes = append(prefixes, k.prefix)
		}
	}
	return prefixes
}

const whatExists = "what exists"

var kindsOfThings []kindOfThing

func makeWhatShouldExist(_ context.Context, a *App, _ tryAgain) (ownChange[*appNode], error) {
	if a.graph.theApp().isAsDesired() {
		return nil, nil
	}
	return func(n *appNode) error {
		should, is := n.desired.Load(), map[string]statustree.Node{}
		var came []thing
		for name := range should.All() {
			there, made := n.standing(name)
			if made != nil {
				x := made()
				a.graph.join(x)
				came = append(came, x)
				there = x
			}
			if there != nil {
				is[name] = there
			}
		}
		moved := n.exists.Becomes(is)
		redrawn := false
		for _, lines := range []func(statustree.Node) []line{n.linesThatStay, n.linesOf} {
			for _, x := range n.exists.All() {
				if of, tended := x.(thing); tended {
					redrawn = of.tendedBy().goTo(lines(x)) || redrawn
					of.tendedBy().goesInCircles(n.circlesOf(x))
				}
			}
		}
		for _, key := range moved {
			a.graph.writer.says(change{key, anyone})
		}
		if len(moved) > 0 {
			a.graph.writer.wider.Forget(func(by statustree.Node) bool { return n.exists.At(by.Key()) != by })
			a.graph.writer.says(change{n.Key(), anyone})
		}
		if len(moved) > 0 || redrawn {
			a.graph.writer.says(change{partOf(n.Key(), whatExists), whoeverNamesIt})
		}
		if len(moved) == 0 {
			return nil
		}
		err := a.graph.whatsGoneListensNoMore()
		a.graph.listensFromNow(slices.Values(came))
		return err
	}, nil
}

func (n *appNode) isAsDesired() bool {
	stand := 0
	for name := range n.desired.Load().All() {
		there, made := n.standing(name)
		if made != nil {
			return false
		}
		if of, tended := there.(thing); tended && (!slices.Equal(of.tendedBy().goesTo(), n.linesOf(there)) || !evaluating.Same(of.tendedBy().itsCircles(), n.circlesOf(there))) {
			return false
		}
		if there != nil {
			stand++
		}
	}
	return stand == len(n.exists.All())
}

func (n *appNode) linesOf(x statustree.Node) []line {
	if x == statustree.Node(n) {
		return n.linesRightBelow()
	}
	says, _ := n.desired.Load().Of(x.Key())
	return linesFor(says.LinesInNoCircle(), n.exists.At)
}

func (n *appNode) linesThatStay(x statustree.Node) []line {
	should := n.linesOf(x)
	return slices.DeleteFunc(slices.Clone(x.(thing).tendedBy().goesTo()), func(l line) bool { return !slices.Contains(should, l) })
}

func (n *appNode) circlesOf(x statustree.Node) [][]string {
	says, _ := n.desired.Load().Of(x.Key())
	return says.Circles
}

func (n *appNode) linesRightBelow() (is []line) {
	for _, name := range n.desired.Load().BelowTheApp() {
		if to := n.exists.At(name); to != nil {
			is = append(is, line{to: to})
		}
	}
	return is
}

func (n *appNode) standing(name string) (there statustree.Node, made func() thing) {
	there = n.exists.At(name)
	is, of := n.partNamed(name), kindNamed(name)
	fromAFile := is == nil || of != nil && !n.desired.Load().SaidByTheAppAlone(name)
	if _, isAFiles := there.(definedByFile); there != nil && (is == nil || isAFiles == fromAFile) {
		return there, nil
	}
	if fromAFile {
		return nil, of
	}
	return nil, is.made
}

func linesFor(names []desired.Line, at func(name string) statustree.Node) (is []line) {
	for _, l := range names {
		if to := at(l.To); to != nil {
			is = append(is, line{to, l.Off})
		}
	}
	return is
}

func (n *appNode) partNamed(name string) *part {
	if i := slices.IndexFunc(n.boot, func(p part) bool { return p.name == name }); i >= 0 {
		return &n.boot[i]
	}
	return nil
}

func kindNamed(key string) func() thing {
	for _, k := range kindsOfThings {
		if name, is := strings.CutPrefix(key, k.prefix); is {
			return func() thing { return k.named(name) }
		}
	}
	return nil
}

func (g *graph) whatExists() evaluating.Input[[]statustree.Node] {
	return evaluating.State(partOf((&appNode{}).Key(), whatExists), func() []statustree.Node { return g.exists.All() })
}

func alongWhatExists[N statustree.Node, V any](g *graph, of func(N) evaluating.Input[V]) evaluating.Input[[]V] {
	return evaluating.Each(g.whatExists(), func(all []statustree.Node) (each []evaluating.Input[V]) {
		for _, n := range all {
			if x, is := n.(N); is {
				each = append(each, of(x))
			}
		}
		return each
	})
}
