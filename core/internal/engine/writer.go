package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

func (g *graph) apply(ms ...Mutation) error { return g.applyFor(context.Background(), ms...) }

func (g *graph) applyFor(by context.Context, ms ...Mutation) error {
	return g.Write(by, g.changing(ms))
}

func (g *graph) changing(ms []Mutation) func(w looper.Write) error {
	return func(w looper.Write) error {
		for _, m := range ms {
			if err := m.apply(w, g); err != nil {
				return err
			}
		}
		return nil
	}
}

type Mutation interface {
	apply(w looper.Write, g *graph) error
}

type changeOf[T thing] struct {
	of     T
	change looper.Change[T]
}

func (c *changeOf[T]) apply(w looper.Write, _ *graph) error { return c.change(w, c.of) }
