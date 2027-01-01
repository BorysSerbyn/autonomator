package engine

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

const followedFor = time.Minute

var errStillFollows = errors.New("what follows is still going on after a minute")

func aMinuteAtMost(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, followedFor, errStillFollows)
}

const itChanged = "changed"

func (g *graph) tellsOfWhatChanged(by context.Context, said []change, awaited bool) (heeded func(ctx context.Context) error) {
	ev := sequencer.Event{Stream: stateChanges, Type: itChanged, Parts: partsOfWhatWasSaid(said)}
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

func partsOfWhatWasSaid(said []change) []occurrence.Part {
	toAny := map[string]bool{}
	for _, c := range said {
		toAny[c.piece] = toAny[c.piece]
		if c.to != whoeverNamesIt {
			toAny[c.thing()] = toAny[c.thing()] || c.to == anyone
		}
	}
	parts := make([]occurrence.Part, 0, len(toAny))
	for _, name := range slices.Sorted(maps.Keys(toAny)) {
		parts = append(parts, occurrence.Part{Name: name, ToAny: toAny[name]})
	}
	return parts
}
