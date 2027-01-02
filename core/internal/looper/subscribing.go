package looper

import (
	"maps"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
)

const WhoListensToIt = "who listens to it"

func (l *Loop) WhoListensTo(stream string) (each []Thing) {
	for _, h := range l.sequencer.WhoHears(stream) {
		if x := hookOf(h).of.thing; !slices.Contains(each, x) {
			each = append(each, x)
		}
	}
	slices.SortFunc(each, func(a, b Thing) int { return strings.Compare(a.Key(), b.Key()) })
	return each
}

type list struct {
	hears   []sequencer.Topic
	restsOn []string
}

func (l *Loop) listOf(h *Hook) list {
	a := l.app.app()
	waitsFor := func(what string) list { return list{restsOn: []string{PartOf(l.app.Key(), what)}} }
	switch h.Kind() {
	case sequencer.Evaluator:
		if a.started.Load() == nil {
			return waitsFor(thatItStarted)
		}
		hears, restsOn := h.hears()
		return list{append([]sequencer.Topic{}, hears...), restsOn}
	case AController, AnActuator:
		if h.kind != sequencer.Builder && a.began.Load() == nil {
			return waitsFor(thatItBegan)
		}
	}
	hears, restsOn := h.hears()
	return list{hears, restsOn}
}

func (l *Loop) listsOf(hooks []*Hook) map[*Hook]list {
	each := make(map[*Hook]list, len(hooks))
	for _, h := range hooks {
		each[h] = l.listOf(h)
	}
	return each
}

func (l *Loop) keepsTheSubscriptions(Turn) (Change[Thing], error) {
	var hooks []*Hook
	var at int
	l.Between(func() { hooks, at = slices.Collect(maps.Keys(l.listsMoved)), l.state.Writes() })
	each := l.listsOf(hooks)
	return func(Write, Thing) error {
		for h, is := range each {
			switch {
			case !l.listsMoved[h]:
				delete(each, h)
			case l.state.MovedSince(at, is.restsOn):
				each[h] = l.listOf(h)
			}
		}
		return l.listens(each)
	}, nil
}

func (l *Loop) listensFromNow(things []Thing) {
	var hooks []*Hook
	for _, x := range things {
		hooks = append(hooks, x.node().hooks...)
		for _, e := range x.node().evaluators {
			hooks = append(hooks, e.hook)
		}
	}
	if err := l.listens(l.listsOf(hooks)); err != nil {
		l.movesLists(hooks...)
	}
}

func (l *Loop) movesLists(of ...*Hook) {
	for _, h := range of {
		l.listsMoved[h] = true
	}
	l.Moved(PartOf(l.app.Key(), whoseListsMoved))
}

func (l *Loop) listens(each map[*Hook]list) error {
	hear := map[sequencer.Hook][]sequencer.Topic{}
	for h, is := range each {
		if !l.sequencer.HearsAlready(h.fires(), is.hears) {
			hear[h.fires()] = is.hears
		}
	}
	if err := l.subscribes(hear); err != nil {
		return err
	}
	l.state.ListenNoMore(maps.Keys(each))
	for h, is := range each {
		delete(l.listsMoved, h)
		l.state.Listens(h, func() { l.movesLists(h) }, is.restsOn...)
	}
	return nil
}

func (l *Loop) subscribes(hear map[sequencer.Hook][]sequencer.Topic) error {
	if len(hear) == 0 {
		return nil
	}
	return l.sequencer.Subscribe(hear)
}

func (l *Loop) listensToWhatCame(came []Thing) error {
	isGone := func(h *Hook) bool { return !l.stands(h) }
	hear := map[sequencer.Hook][]sequencer.Topic{}
	for _, h := range l.sequencer.Subscribers(func(h sequencer.Hook) bool { return isGone(hookOf(h)) }) {
		hear[h] = nil
	}
	maps.DeleteFunc(l.listsMoved, func(h *Hook, _ bool) bool { return isGone(h) })
	l.state.NoMoreOf(func(by any) bool {
		if h, isList := by.(*Hook); isList {
			return isGone(h)
		}
		x := by.(Thing)
		return l.At(x.Key()) != x
	})
	err := l.subscribes(hear)
	l.listensFromNow(came)
	return err
}
