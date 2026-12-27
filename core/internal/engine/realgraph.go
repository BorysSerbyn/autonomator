package engine

import (
	"context"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type kindOfThing struct {
	prefix string
	named  func(name string) thing
}

var kindsOfThings []kindOfThing

func makeWhatShouldExist(_ context.Context, a *App, _ tryAgain) (ownChange[*appNode], error) {
	return func(n *appNode) error {
		should, is := n.desired.Load(), map[string]statustree.Node{}
		for name := range should.All() {
			if there := n.exists.At(name); there != nil && n.standsFor(there) {
				is[name] = there
			} else if made := n.making(name); made != nil {
				x := made()
				a.graph.join(x)
				is[name] = x
			}
		}
		for _, x := range n.exists.All() {
			if is[x.Key()] == nil && holdsItself(x) {
				is[x.Key()] = x
			}
		}
		moved := n.exists.Becomes(is)
		for _, x := range n.exists.All() {
			if of, tended := x.(thing); tended {
				says, _ := should.Of(x.Key())
				of.tendedBy().goTo(linesFor(says.Lines, n.exists.At))
			}
		}
		for _, key := range moved {
			a.graph.writer.says(key, anyone)
		}
		if len(moved) > 0 {
			a.graph.writer.says(n.Key(), anyone)
		}
		return nil
	}, nil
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

func (n *appNode) standsFor(x statustree.Node) bool {
	_, byAFile := x.(definedByFile)
	return n.partNamed(x.Key()) == nil || kindNamed(x.Key()) == nil || byAFile != n.desired.Load().SaidByTheAppAlone(x.Key())
}

func (n *appNode) making(name string) func() thing {
	is, of := n.partNamed(name), kindNamed(name)
	if of != nil && (is == nil || !n.desired.Load().SaidByTheAppAlone(name)) {
		return of
	}
	if is == nil {
		return nil
	}
	return is.made
}

func kindNamed(key string) func() thing {
	for _, k := range kindsOfThings {
		if name, is := strings.CutPrefix(key, k.prefix); is {
			return func() thing { return k.named(name) }
		}
	}
	return nil
}
