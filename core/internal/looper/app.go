package looper

import (
	"context"
	"errors"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/desired"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/existing"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/outside"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/internal/state"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/passing"
)

const (
	WhatShouldExist      = "what should exist"
	KeepsWhatShouldExist = "keep " + WhatShouldExist
	WhatExists           = "what exists"
	WhatsAskedToExist    = "what's asked to exist"
	WhoseListsMoved      = "whose lists moved"
	WhoHearsWhat         = "who hears what"
	ThatItBegan          = "that it began"
	ThatItStarted        = "that it started"
	WhatRunsTheStreams   = "what runs the streams"
	TheLastChanges       = "the last changes"
	AChangeIsOver        = "a change is over"
)

type AppThing interface {
	Thing
	app() *App
}

type App struct {
	loop        *Loop
	shouldExist shouldExist
	looks       state.NamedValue[bool]
	began       began
	started     started
	runner      runsTheStreams
	changes     lastChanges
}

type (
	shouldExist struct {
		state.NamedValue[desired.Graph]
	}
	began          struct{ state.NamedValue[bool] }
	started        struct{ state.NamedValue[bool] }
	runsTheStreams struct{ state.NamedValue[runner] }
	lastChanges    struct{ state.NamedValue[passing.Kept] }

	runner struct{ *outside.Runner }
)

func (*shouldExist) Called() string    { return WhatShouldExist }
func (*began) Called() string          { return ThatItBegan }
func (*started) Called() string        { return ThatItStarted }
func (*runsTheStreams) Called() string { return WhatRunsTheStreams }
func (*lastChanges) Called() string    { return TheLastChanges }

func (r runner) Same(as runner) bool { return r.Runner == as.Runner }

var _ interface{ app() *App } = (*App)(nil)

func (a *App) app() *App { return a }

func isKept[V any](is *V) bool { return is != nil }

func (a *App) MayLook() evaluating.Input[bool] { return evaluating.Of1(&a.looks, isKept) }

func (a *App) HasBegun() evaluating.Input[bool] { return evaluating.Of1(&a.began, isKept) }

func (a *App) HasStarted() evaluating.Input[bool] { return evaluating.Of1(&a.started, isKept) }

func (a *App) RunsStreams() evaluating.Input[bool] { return evaluating.Of1(&a.runner, isKept) }

func (a *App) ShouldExist() *desired.Graph { return a.shouldExist.Load() }

func (l *Loop) Holds(app AppThing) error {
	l.app, l.exists = app, existing.Only[Thing](app)
	app.app().loop = l
	l.exists.Tells(func(moved []string) { l.Moved(append(moved, app.Key(), PartOf(app.Key(), WhatExists))...) })
	l.sequencer.WhatsOver = Event{Stream: StateChanges, About: PartOf(app.Key(), AChangeIsOver)}
	return l.Write(context.Background(), func(w Write) error {
		l.adds(w, app, "")
		l.listensFromNow(l.All())
		return app.app().shouldExist.Holds(w, desired.Only(app.Key()).OnceTheySay(map[string]desired.Says{app.Key(): saidBy(app)}))
	})
}

func (a *App) tends() {
	l, app := a.loop, Thing(a.loop.app)
	Builder(app, Does("keep the subscriptions"), l.keepsTheSubscriptions, ChangeToIts(app, WhoseListsMoved))
	Actuator(app, Does("stop the streams of what's gone"), Pace{}, a.stopsTheStreamsOfWhatsGone, ChangeTo(app))
	Builder(app, Does(KeepsWhatShouldExist), l.keepsWhatShouldExist, ChangeToIts(app, WhatsAskedToExist))
	Builder(app, Does("make "+WhatShouldExist), l.makesWhatShouldExist, ChangeToIts(app, WhatShouldExist))
}

func (l *Loop) LooksAround(ctx context.Context) {
	_ = l.Write(context.Background(), func(w Write) error { return l.app.app().looks.Holds(w, true) })
	_ = l.OnceBuilt(ctx)
}

func (l *Loop) Begins(ctx context.Context) (settled func(ctx context.Context) error, err error) {
	return l.WriteAndFollow(ctx, func(w Write) error {
		a := l.app.app()
		return errors.Join(a.looks.Holds(w, true), a.began.Holds(w, true), a.started.Holds(w, true))
	})
}

func (l *Loop) StartsWithoutBeginning(w Write) { _ = l.app.app().started.Holds(w, true) }

func (a *App) KeepsTheLastChanges(reaching func() (outputs []string)) {
	app := Thing(a.loop.app)
	Unawaited(app, Does("remember the last changes"), func(Turn) (Change[Thing], error) {
		s := a.loop.sequencer
		if !s.AnyOver() {
			return nil, nil
		}
		return func(w Write, _ Thing) error {
			were := a.LastChanges().All()
			last := passing.Last(reaching(), slices.Concat(were, s.TakesOutWhatsOver()))
			if slices.Equal(last, were) {
				return nil
			}
			return a.changes.Holds(w, a.LastChanges().Now(last))
		}, nil
	}, ChangeToIts(app, AChangeIsOver))
}

func (a *App) LastChanges() *passing.Kept { return a.changes.Load() }

func (l *Loop) hearersMoved(of []string) {
	l.Moved(PartOf(l.app.Key(), WhoHearsWhat))
	for _, stream := range of {
		for _, r := range l.whatRuns(stream) {
			l.Moved(PartOf(r.of.thing.Key(), WhoListensToIt), r.of.thing.Key())
		}
	}
}
