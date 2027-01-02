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
	until := time.Now().Add(followedFor)
	return func(ctx context.Context) error {
		enough, done := context.WithDeadlineCause(ctx, until, errStillFollows)
		defer done()
		_ = over(enough)
		return ctx.Err()
	}
}

func (g *graph) appliesAndSettles(ctx context.Context, m Mutation) error {
	over, err := g.WriteAndFollow(ctx, g.changing(m))
	if err != nil {
		return err
	}
	return aMinuteOf(over)(ctx)
}

func (g *graph) follows(ctx context.Context, evs []looper.Event) error {
	return g.Follows(ctx, evs...)(ctx)
}

func (g *graph) followsForAMinute(ctx context.Context, evs []looper.Event) error {
	enough, done := aMinuteAtMost(ctx)
	defer done()
	return g.follows(enough, evs)
}
