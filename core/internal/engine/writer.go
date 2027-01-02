package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
)

func (w *writer) apply(ms ...Mutation) error { return w.applyFor(context.Background(), ms...) }

func (w *writer) applyFor(by context.Context, ms ...Mutation) error {
	return w.g.state.Write(by, func(is state.Write) error {
		for _, m := range ms {
			if err := m.apply(is, w.g); err != nil {
				return err
			}
		}
		return nil
	})
}

type Mutation interface {
	apply(w state.Write, g *graph) error
}
