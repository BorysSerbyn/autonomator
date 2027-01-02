package looper

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
)

type Implying interface{ Implies() desired.Says }

type RightBelowTheApp interface{ BelowTheApp() Place }

type Place int

const notRightBelow Place = 0

func (at Place) OnlyIf(so bool) Place {
	if so {
		return at
	}
	return notRightBelow
}

type DecidesForOthers interface{ DecidesWhatOthersSay() }

func saidBy(x Thing) (says desired.Says) {
	if of, implies := x.(Implying); implies {
		says = of.Implies()
	}
	if of, may := x.(RightBelowTheApp); may {
		if place := of.BelowTheApp(); place != notRightBelow {
			says = says.RightBelowTheApp(int(place), x.Key())
		}
	}
	return says
}

func (n *Node) ImpliesByIts(value string) { n.asksToExist(PartOf(n.thing.Key(), value)) }

func (n *Node) asksToExist(once string) {
	l, x := n.loop, n.thing
	l.state.Listens(x, func() {
		l.maySayOther[x] = true
		l.Moved(PartOf(l.app.Key(), whatsAskedToExist))
	}, once)
}

func (l *Loop) keepsWhatShouldExist(Turn) (Change[Thing], error) {
	return func(w Write, _ Thing) error {
		if !l.anySaysOther() {
			return nil
		}
		should := &l.app.app().shouldExist
		is := l.decided()
		if changed := is.Since(*should.Load()); changed != "" && l.app.app().began.Load() != nil {
			l.Log("what should exist changed: %s", changed)
		}
		return should.Holds(w, is)
	}, nil
}

func (l *Loop) anySaysOther() bool {
	defer clear(l.maySayOther)
	for x := range l.maySayOther {
		if _, decides := x.(DecidesForOthers); l.saysOther(x) || decides && slices.ContainsFunc(l.All(), l.saysOther) {
			return true
		}
	}
	return false
}

func (l *Loop) shouldBe(name string) (is desired.Thing, should bool) {
	return l.app.app().ShouldExist().Of(name)
}

func (l *Loop) saysOther(x Thing) bool {
	was, _ := l.shouldBe(x.Key())
	return !was.Same(saidBy(x))
}

func (l *Loop) ShouldExist(x Thing) bool {
	_, should := l.shouldBe(x.Key())
	return should && l.At(x.Key()) == x
}

func (l *Loop) decided() desired.Graph {
	said := map[string]desired.Says{}
	for _, x := range l.All() {
		said[x.Key()] = saidBy(x)
	}
	return l.app.app().ShouldExist().OnceTheySay(said)
}

func (l *Loop) makesWhatShouldExist(Turn) (Change[Thing], error) {
	if l.isAsDesired() {
		return nil, nil
	}
	return func(w Write, _ Thing) error {
		is := map[string]Thing{}
		var came []Thing
		for name := range l.app.app().ShouldExist().All() {
			there, how, makes := l.standing(name)
			if makes != nil {
				there = makes(w)
				l.adds(w, there, how)
				came = append(came, there)
			}
			if there != nil {
				is[name] = there
			}
		}
		moved := l.exists.Becomes(is)
		for _, lines := range []func(Thing) Lines{l.linesThatStay, l.linesOf} {
			for _, x := range l.All() {
				x.node().goesTo(w, lines(x), l.circlesOf(x))
			}
		}
		if !moved {
			return nil
		}
		return l.listensToWhatCame(came)
	}, nil
}

func (l *Loop) adds(w Write, x Thing, how string) {
	n := x.node()
	n.loop, n.thing, n.made = l, x, how
	l.state.Keeps(x, x.Key(), "")
	if x == Thing(l.app) {
		l.app.app().tends()
	}
	x.Tend()
	if l.EachHas != nil {
		l.EachHas(x)
	}
	n.seesWhatsStuck(w)
	n.asksToExist(x.Key())
	Covers(x, ChangeToIts(l.app, WhatExists), ChangeToWhatIts(x, &n.lines))
}

func (l *Loop) isAsDesired() bool {
	stand := 0
	for name := range l.app.app().ShouldExist().All() {
		there, _, makes := l.standing(name)
		if makes != nil {
			return false
		}
		if there != nil {
			if n := there.node(); !n.Lines().Same(l.linesOf(there)) || !evaluating.Same(n.Circles(), l.circlesOf(there)) {
				return false
			}
			stand++
		}
	}
	return stand == len(l.All())
}

func (l *Loop) standing(name string) (there Thing, how string, makes func(w Write) Thing) {
	if name == l.app.Key() {
		return l.app, "", nil
	}
	how, makes = l.Made(name, l.app.app().ShouldExist().SaidByTheAppAlone(name))
	if there = l.At(name); there != nil && (makes == nil || there.node().made == how) {
		return there, how, nil
	}
	return nil, how, makes
}

func (l *Loop) linesOf(x Thing) (is Lines) {
	if x == Thing(l.app) {
		for _, name := range l.app.app().ShouldExist().BelowTheApp() {
			if to := l.At(name); to != nil {
				is = append(is, Line{To: to})
			}
		}
		return is
	}
	says, _ := l.shouldBe(x.Key())
	for _, to := range says.LinesInNoCircle() {
		if there := l.At(to.To); there != nil {
			is = append(is, Line{there, to.Off})
		}
	}
	return is
}

func (l *Loop) linesThatStay(x Thing) Lines {
	should := l.linesOf(x)
	return slices.DeleteFunc(slices.Clone(x.node().Lines()), func(to Line) bool { return !slices.Contains(should, to) })
}

func (l *Loop) circlesOf(x Thing) [][]string {
	says, _ := l.shouldBe(x.Key())
	return says.Circles
}

func (l *Loop) WhatExists() evaluating.Input[[]Thing] {
	return evaluating.State(PartOf(l.app.Key(), WhatExists), l.All)
}
