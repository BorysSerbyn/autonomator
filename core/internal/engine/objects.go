package engine

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
)

type savedThing interface {
	statustree.UserDefined
	saved() any
	restore(states atomicfile.States, key string) error
}

type edge struct {
	to  Dependency
	off bool
}

func (g *graph) join(n statustree.Node) {
	if o, mine := n.(savedThing); mine {
		g.restored(o)
	}
	if t, tended := n.(thing); tended {
		t.joined(g)
		g.eachValueSays(reflect.ValueOf(t).Elem(), t.Key(), "")
		t.tend(g)
		t.tendedBy().seesWhatsStuck()
		for _, s := range t.tendedBy().streams {
			g.eachValueSays(reflect.ValueOf(s).Elem(), t.Key(), s.Name)
		}
	}
}

func (g *graph) restored(o savedThing) {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := o.Key()
	if err := o.restore(g.untaken.all(), key); err != nil {
		path := g.app.Layout.StateOf(key)
		g.unreadable[path] = append(g.unreadable[path], g.app.Layout.called(path)+" couldn't be read: "+err.Error())
	}
}

func made[T statustree.Node](g *graph, n T) (T, bool) {
	is, ok := g.exists.At(n.Key()).(T)
	return is, ok && reflect.TypeOf(is) == reflect.TypeOf(n)
}

func known[T statustree.Node](g *graph, n T) T {
	is, _ := made(g, n)
	return is
}

func (g *graph) has(key string) bool { return g.exists.At(key) != nil }

func all[T statustree.Node](g *graph) []T {
	var out []T
	for _, n := range g.exists.All() {
		if n, ok := n.(T); ok {
			out = append(out, n)
		}
	}
	return out
}

func installed[T statustree.Node](g *graph) []T {
	return slices.DeleteFunc(all[T](g), func(n T) bool {
		p, may := statustree.Node(n).(interface{ present() bool })
		return may && !p.present()
	})
}

func (g *graph) needsTakenIn(n statustree.Node) error {
	if of, needs := n.(needing); needs {
		return needsAre(n, of.needs(), takenIn)
	}
	return nil
}

func takenIn(n statustree.Node) bool {
	of, takes := n.(interface{ TakenIn() bool })
	return !takes || of.TakenIn()
}

func isChecked(n statustree.Node) bool { return verdictNow(n).Checked() }

type errNotMadeYet string

func (e errNotMadeYet) Error() string { return "the " + calledByKey(string(e)) + " isn't read yet" }

func needsAre(n statustree.Node, needed Dependencies, is func(statustree.Node) bool) error {
	seen := map[string]bool{}
	var in func(n statustree.Node, needed Dependencies) error
	in = func(n statustree.Node, needed Dependencies) error {
		for _, d := range needed {
			if seen[d.To] {
				continue
			}
			seen[d.To] = true
			to := edgesTo(n, Dependencies{d})
			if len(to) == 0 {
				return errNotMadeYet(d.To)
			}
			if !is(to[0].to) {
				return fmt.Errorf("the %s isn't read yet", calledByKey(d.To))
			}
			if of, needs := to[0].to.(needing); needs {
				if err := in(of, of.needs()); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return in(n, needed)
}

func calledByKey(key string) string { return strings.Replace(key, ":", " ", 1) }

func copied[T any](p *T) *T {
	if p == nil {
		return nil
	}
	c := *p
	return &c
}

type placeBelowTheApp int

const (
	notRightBelow placeBelowTheApp = iota
	amongItsParts
	amongMyAutomations
	amongTheAppsHeldClosed
	amongTheRemotes
)

type rightBelowTheApp interface {
	statustree.Node
	belowTheApp() placeBelowTheApp
}

func (at placeBelowTheApp) onlyIf(so bool) placeBelowTheApp {
	if so {
		return at
	}
	return notRightBelow
}

type leafOfTheApp struct{}

func (leafOfTheApp) belowTheApp() placeBelowTheApp { return amongItsParts }
