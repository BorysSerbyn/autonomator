package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper"
)

func (g *graph) apply(m Mutation) error { return g.Write(context.Background(), g.changing(m)) }

func (g *graph) changing(m Mutation) func(w looper.Write) error {
	return func(w looper.Write) error { return m.apply(w, g) }
}

type Mutation interface {
	apply(w looper.Write, g *graph) error
}

type changeOf[T thing] struct {
	of     T
	change looper.Change[T]
}

func (c *changeOf[T]) apply(w looper.Write, _ *graph) error { return c.change(w, c.of) }
