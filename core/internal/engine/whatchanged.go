package engine

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const followedFor = time.Minute

var errStillFollows = errors.New("what follows is still going on after a minute")

func aMinuteAtMost(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, followedFor, errStillFollows)
}

const itChanged = "changed"

func (g *graph) tellsOfWhatChanged(by context.Context, said []change, awaited bool) (heeded func(ctx context.Context) error) {
	ev := sequencer.Event{Stream: stateChanges, Type: itChanged, Parts: g.whatIsTold(said)}
	if !awaited {
		g.sequencer.Takes(by, ev)
		return nil
	}
	over := g.sequencer.Follows(by, ev)
	return func(ctx context.Context) error {
		enough, done := aMinuteAtMost(ctx)
		defer done()
		_ = over(enough)
		return ctx.Err()
	}
}

type widerStreams map[string][]widerStream

type widerStream struct {
	named string
	by    statustree.Node
}

func (g *graph) wider(by thing, what string, covers ...fromStateChange) fromStateChange {
	is := fromStateChange{part: partOf(by.Key(), what), of: covers[len(covers)-1].of, covers: covers}
	for _, t := range covers {
		g.alsoTells(by, t, is)
	}
	return is
}

func (g *graph) alsoTells(by thing, narrower, wider fromStateChange) {
	if g.writer.wider == nil {
		g.writer.wider = widerStreams{}
	}
	g.writer.wider[narrower.part] = append(g.writer.wider[narrower.part], widerStream{wider.part, by})
}

func (g *graph) tellsNoMoreForWhatsGone() {
	gone := func(w widerStream) bool { return g.exists.At(w.by.Key()) != w.by }
	for narrower, each := range g.writer.wider {
		if g.writer.wider[narrower] = slices.DeleteFunc(each, gone); len(g.writer.wider[narrower]) == 0 {
			delete(g.writer.wider, narrower)
		}
	}
}

func (g *graph) whatIsTold(said []change) []occurrence.Part {
	toAny := map[string]bool{}
	tells := func(part string, toIt bool) {
		toAny[part] = toAny[part] || toIt
		for _, wider := range g.writer.wider[part] {
			toAny[wider.named] = false
		}
	}
	for _, c := range said {
		tells(c.piece, false)
		if c.to != whoeverNamesIt {
			tells(c.thing(), c.to == anyone)
		}
	}
	if g.theApp().isAskedAnew(toAny) {
		tells(partOf(theAppsKey, whatsAskedToExist), false)
	}
	parts := make([]occurrence.Part, 0, len(toAny))
	for _, name := range slices.Sorted(maps.Keys(toAny)) {
		parts = append(parts, occurrence.Part{Name: name, ToAny: toAny[name]})
	}
	return parts
}
