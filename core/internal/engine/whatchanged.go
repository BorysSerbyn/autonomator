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
	ev := sequencer.Event{Stream: stateChanges, Type: itChanged, Parts: g.whatIsTold(said)}
	if !awaited {
		g.sequencer.Takes(by, ev)
		return nil
	}
	return g.sequencer.Follows(by, ev)
}

func (g *graph) whatIsTold(said []change) []occurrence.Part {
	told := map[string]bool{}
	tells := func(part string) {
		told[part] = true
		for _, wider := range g.writer.wider.Over(part) {
			told[wider] = true
		}
	}
	for _, c := range said {
		tells(c.piece)
		if c.to != whoeverNamesIt {
			tells(c.thing())
		}
	}
	for _, asks := range g.writer.alsoTells {
		if stream, so := asks(told); so {
			tells(stream)
		}
	}
	parts := make([]occurrence.Part, 0, len(told))
	for _, name := range slices.Sorted(maps.Keys(told)) {
		parts = append(parts, occurrence.Part{Name: name})
	}
	return parts
}
