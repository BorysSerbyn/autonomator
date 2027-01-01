package engine

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
)

const followedFor = time.Minute

var errStillFollows = errors.New("what follows is still going on after a minute")

func aMinuteAtMost(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, followedFor, errStillFollows)
}

func (g *graph) tellsOfWhatChanged(by context.Context, said []change, awaited bool) (heeded func(ctx context.Context) error) {
	signals := g.whatIsTold(said)
	if !awaited {
		g.sequencer.Takes(by, signals...)
		return nil
	}
	return g.sequencer.Follows(by, signals...)
}

func signalOf(stream string) sequencer.Event {
	return sequencer.Event{Stream: stateChanges, About: stream}
}

func (g *graph) whatIsTold(said []change) []sequencer.Event {
	told := map[string]bool{}
	tells := func(stream string) {
		told[stream] = true
		for _, wider := range g.writer.wider.Over(stream) {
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
	signals := make([]sequencer.Event, 0, len(told))
	for _, stream := range slices.Sorted(maps.Keys(told)) {
		signals = append(signals, signalOf(stream))
	}
	return signals
}
