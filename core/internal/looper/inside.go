package looper

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/inside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
)

type Inside struct{ l *Loop }

func (l *Loop) Inside(inside.Key) Inside { return Inside{l} }

func (in Inside) BeforeEach(do func(h *Hook)) (noMore func()) {
	s := in.l.sequencer
	stands := s.Stands
	s.Stands = func(h sequencer.Hook) bool {
		do(hookOf(h))
		return stands(h)
	}
	return func() { s.Stands = stands }
}

func (in Inside) Fires(ctx context.Context, h *Hook, with ...Event) (done func(ctx context.Context) error) {
	_ = in.l.OnceBuilt(ctx)
	return in.l.sequencer.Gives(h.fires(), with...)
}

func (in Inside) Busy(hook string) bool { return in.l.sequencer.Busy(hook) }

func (in Inside) EachWrite(tells func(pieces []string) (follows bool)) (noMore func()) {
	signals := in.l.state.Signals
	in.l.Between(func() {
		in.l.state.Signals = func(by context.Context, pieces []string) {
			if tells(pieces) {
				signals(by, pieces)
			}
		}
	})
	return func() { in.l.Between(func() { in.l.state.Signals = signals }) }
}

func (in Inside) WhoHears(ev Event) (hooks []*Hook) {
	for h := range in.l.Hooks() {
		_, wanted := h.fires().Wants(ev)
		hears, _ := h.hears()
		if wanted && slices.ContainsFunc(hears, func(t sequencer.Topic) bool { return t.From == ev.Stream && (t.What == "" || t.What == ev.About) }) {
			hooks = append(hooks, h)
		}
	}
	return hooks
}

func (in Inside) everyHook() (hooks []*Hook) {
	for _, x := range in.l.All() {
		hooks = append(hooks, x.node().hooks...)
		for _, e := range x.node().evaluators {
			hooks = append(hooks, e.hook)
		}
	}
	return hooks
}

func (in Inside) Subscribed(h *Hook) bool {
	return in.l.sequencer.HearsAlready(h.fires(), in.l.listOf(h).hears)
}

func (in Inside) HearsFromNow(h *Hook) error {
	hears, _ := h.hears()
	return in.l.sequencer.Subscribe(map[sequencer.Hook][]sequencer.Topic{h.fires(): hears})
}

func (in Inside) HearsNothing(h *Hook) error {
	return in.l.sequencer.Subscribe(map[sequencer.Hook][]sequencer.Topic{h.fires(): nil})
}

func (in Inside) LeftBehind() (hooks []*Hook) {
	for _, h := range in.l.sequencer.Subscribers(func(h sequencer.Hook) bool { return !in.l.stands(hookOf(h)) }) {
		hooks = append(hooks, hookOf(h))
	}
	return hooks
}

func (in Inside) Differ() (differ []string) {
	for _, h := range in.everyHook() {
		if !in.Subscribed(h) {
			differ = append(differ, h.Name()+" has other subscriptions than its triggers ask for")
		}
	}
	for _, h := range in.LeftBehind() {
		differ = append(differ, h.Name()+" is gone and still subscribed")
	}
	return differ
}

func (in Inside) PiecesEachRestsOn() map[string][]string {
	each := map[string][]string{}
	for _, h := range in.everyHook() {
		is := in.l.listOf(h)
		for _, t := range is.hears {
			if t.From == StateChanges {
				is.restsOn = append(is.restsOn, t.What)
			}
		}
		each[h.Name()] = is.restsOn
	}
	return each
}

func (in Inside) HearsItsNewHooks(_ Write, x Thing) { in.l.listensFromNow([]Thing{x}) }

func (in Inside) Only(stand func(x Thing) bool) (asBefore func()) {
	all := map[string]Thing{}
	for _, x := range in.l.All() {
		all[x.Key()] = x
	}
	some := maps.Clone(all)
	maps.DeleteFunc(some, func(_ string, x Thing) bool { return !stand(x) })
	in.l.Between(func() { in.l.exists.Becomes(some) })
	return func() { in.l.Between(func() { in.l.exists.Becomes(all) }) }
}

func (in Inside) IsStuck(w Write, h *Hook, past time.Duration) error {
	return h.of.stuck.Holds(w, stuckHooks{h.Name(): past})
}

func (in Inside) Ran(h *Hook, failed error) { h.of.ran(h, "", failed) }

func (in Inside) Does(j Job) error { return in.l.dispatcher.Takes(context.Background(), j) }

func (in Inside) FiresUnder(ctx context.Context, h *Hook, with ...Event) error {
	return h.fires().Fire(ctx, Fired{Events: with})
}
