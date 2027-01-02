package engine

import (
	"context"
	"errors"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/loopertest"
)

const aTest = "a test"

func (g *graph) inside() looper.Inside { return loopertest.Inside(g.Loop) }

func (g *graph) asksFor(ctx context.Context, hooks ...*looper.Hook) (ran func(ctx context.Context) error) {
	each := make([]func(context.Context) error, len(hooks))
	for i, h := range hooks {
		each[i] = g.inside().Fires(ctx, h, looper.Event{Stream: aTest})
	}
	return func(ctx context.Context) error {
		var errs []error
		for _, ended := range each {
			errs = append(errs, ended(ctx))
		}
		return errors.Join(append(errs, g.onceDone(ctx, hooks...))...)
	}
}

func (g *graph) run(ctx context.Context, hooks ...*looper.Hook) error {
	return g.asksFor(ctx, hooks...)(ctx)
}

func firstSensor(of thing) *looper.Hook {
	for h := range of.tendedBy().Hooks() {
		if h.Kind() == looper.ASensor {
			return h
		}
	}
	return nil
}
