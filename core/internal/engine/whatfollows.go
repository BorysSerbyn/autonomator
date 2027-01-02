package engine

import (
	"context"
	"errors"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

const followedFor = time.Minute

var errStillFollows = errors.New("what follows is still going on after a minute")

func aMinuteAtMost(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, followedFor, errStillFollows)
}

func aMinuteOf(over func(context.Context) error) (settled func(context.Context) error) {
	return func(ctx context.Context) error {
		enough, done := aMinuteAtMost(ctx)
		defer done()
		_ = over(enough)
		return ctx.Err()
	}
}

func (g *graph) applies(ctx context.Context, ms ...Mutation) (settled func(context.Context) error, err error) {
	over, err := g.WriteAndFollow(ctx, g.changing(ms))
	return aMinuteOf(over), err
}

func (g *graph) appliesAndSettles(ctx context.Context, ms ...Mutation) error {
	settled, err := g.applies(ctx, ms...)
	if err != nil {
		return err
	}
	return settled(ctx)
}

func (g *graph) follows(ctx context.Context, evs []looper.Event) error {
	return g.Follows(ctx, evs...)(ctx)
}

func (g *graph) followsForAMinute(ctx context.Context, evs []looper.Event) error {
	enough, done := aMinuteAtMost(ctx)
	defer done()
	return g.follows(enough, evs)
}
