package engine

import (
	"context"
	"maps"
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
)

func (g *graph) tellsOfWhatChanged(by context.Context, said []change, awaited bool) (heeded func(ctx context.Context) error) {
	signals := g.whatIsTold(said)
	if !awaited {
		g.sequencer.Takes(by, signals...)
		return nil
	}
	return g.sequencer.Follows(by, signals...)
}

func (g *graph) whatIsTold(said []change) []sequencer.Event {
	told := map[string]bool{}
	tells := func(stream string) {
		told[stream] = true
		for _, wider := range g.wider.Over(stream) {
			told[wider] = true
		}
	}
	for _, c := range said {
		tells(c.piece)
		if c.to != whoeverNamesIt {
			tells(c.thing())
		}
	}
	if g.theApp().asksAnew(said) {
		tells(partOf(theAppsKey, whatsAskedToExist))
	}
	if g.lists.Changed(maps.Keys(told)) {
		tells(partOf(theAppsKey, whoseListsMoved))
	}
	signals := make([]sequencer.Event, 0, len(told))
	for _, stream := range slices.Sorted(maps.Keys(told)) {
		signals = append(signals, signalOf(stream))
	}
	return signals
}
