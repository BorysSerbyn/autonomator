package looper

import (
	"context"
	"iter"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/dispatcher"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/going"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
)

type Loop struct {
	Kinds
	Going *going.Count

	app         AppThing
	exists      *existing.List[Thing]
	state       *state.State
	sequencer   *sequencer.Sequencer
	dispatcher  *dispatcher.Dispatcher
	listsMoved  map[*Hook]bool
	maySayOther map[Thing]bool
}

type Kinds struct {
	Made    func(name string, saidByTheAppAlone bool) (how string, makes func(w Write) Thing)
	EachHas func(x Thing)
	Why     func(err error) string
	InAWord func(output any) string
	Log     func(format string, args ...any)
}

type (
	Write     = state.Write
	NotItsOwn = state.NotItsOwn

	Value[V any]                    = state.Value[V]
	NamedValue[V any]               = state.NamedValue[V]
	Stored[Reads, Changes any]      = state.Stored[Reads, Changes]
	NamedStored[Reads, Changes any] = state.NamedStored[Reads, Changes]
)

func New(kinds Kinds) *Loop {
	l := &Loop{Kinds: kinds, Going: &going.Count{}, state: state.New(), listsMoved: map[*Hook]bool{}, maySayOther: map[Thing]bool{}}
	l.state.Signals = func(by context.Context, pieces []string) { l.sequencer.Takes(by, changesOf(pieces)...) }
	l.state.HandsOn = func(evs []Event) { l.sequencer.Takes(l.sequencer.WaitsUnder(), evs...) }
	l.sequencer = &sequencer.Sequencer{Going: l.Going, Stands: func(h sequencer.Hook) bool { return l.stands(hookOf(h)) }, StuckOrNot: l.seesWhatsStuck, Between: l.state.Between,
		Changes: StateChanges, Time: string(ItsTime), Subscribed: l.hearersMoved}
	l.dispatcher = &dispatcher.Dispatcher{Going: l.Going, Under: l.sequencer.Under, Write: l.Write, Moved: l.jobsMoved, IsOver: l.oneIsOver, Heard: l.turnsAreHeard}
	return l
}

func changesOf(pieces []string) []Event {
	evs := make([]Event, len(pieces))
	for i, piece := range pieces {
		evs[i] = Event{Stream: StateChanges, About: piece}
	}
	return evs
}

func (l *Loop) At(key string) Thing { return l.exists.At(key) }

func (l *Loop) All() []Thing { return l.exists.All() }

func (l *Loop) Hooks() iter.Seq[*Hook] {
	return func(yield func(*Hook) bool) {
		for _, x := range l.All() {
			for h := range x.node().Hooks() {
				if !yield(h) {
					return
				}
			}
		}
	}
}

func (l *Loop) stands(h *Hook) bool { return l.exists.At(h.of.thing.Key()) == h.of.thing }

func (l *Loop) seesWhatsStuck(hook string) {
	_ = l.Write(context.Background(), func(w Write) error {
		for h := range l.Hooks() {
			if h.Name() == hook {
				h.of.seesWhatsStuck(w)
			}
		}
		return nil
	})
}

func (l *Loop) Write(by context.Context, change func(w Write) error) error {
	return l.state.Write(by, change)
}

func (l *Loop) WriteAndFollow(by context.Context, change func(w Write) error) (over func(ctx context.Context) error, err error) {
	following, over := l.Following(by)
	return over, l.state.Write(following, change)
}

func (l *Loop) Following(by context.Context) (following context.Context, over func(ctx context.Context) error) {
	return l.sequencer.Following(by)
}

func (l *Loop) Between(do func()) { l.state.Between(do) }

func (l *Loop) Until(ctx context.Context, so func() bool) error { return l.state.Until(ctx, so) }

func (l *Loop) Changes() <-chan struct{} { return l.state.Changes() }

func (l *Loop) Moved(pieces ...string) { l.state.Moved(pieces...) }

func (l *Loop) Follows(by context.Context, evs ...Event) (over func(ctx context.Context) error) {
	return l.sequencer.Follows(by, evs...)
}

func (l *Loop) Heard(by context.Context, evs ...Event) (done func(ctx context.Context) error) {
	return l.sequencer.Heard(by, evs...)
}

func (l *Loop) OnceBuilt(ctx context.Context) error { return l.sequencer.OnceBuilt(ctx) }

func (l *Loop) OnceDone(ctx context.Context, hooks ...*Hook) error {
	each := make([]*firing, len(hooks))
	for i, h := range hooks {
		each[i] = h.fires()
	}
	return l.sequencer.OnceDone(ctx, each...)
}

func (l *Loop) OnItsOwn(ctx context.Context) context.Context { return l.sequencer.OnItsOwn(ctx) }

func (l *Loop) RunsUnder(ctx context.Context) { l.sequencer.RunsUnder(ctx) }

func (l *Loop) Stops() bool { return l.sequencer.Under().Err() != nil }

func (l *Loop) Close() {
	l.dispatcher.Stops()
	l.sequencer.Close()
}
