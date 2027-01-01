package engine

import (
	"context"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/sequencer"
)

const followedFor = time.Minute

var errStillFollows = errors.New("what follows is still going on after a minute")

func aMinuteAtMost(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, followedFor, errStillFollows)
}

func (g *graph) applies(ctx context.Context, ms ...Mutation) (settled func(context.Context) error, err error) {
	following, over := g.sequencer.Following(ctx)
	err = g.writer.applyFor(following, ms...)
	return func(ctx context.Context) error {
		enough, done := aMinuteAtMost(ctx)
		defer done()
		_ = over(enough)
		return ctx.Err()
	}, err
}

func (g *graph) appliesAndSettles(ctx context.Context, ms ...Mutation) error {
	settled, err := g.applies(ctx, ms...)
	if err != nil {
		return err
	}
	return settled(ctx)
}

func (g *graph) follows(ctx context.Context, evs []sequencer.Event) error {
	return g.sequencer.Follows(ctx, evs...)(ctx)
}

func (g *graph) followsForAMinute(ctx context.Context, evs []sequencer.Event) error {
	enough, done := aMinuteAtMost(ctx)
	defer done()
	return g.follows(enough, evs)
}
