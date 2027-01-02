package engine

import "context"

func (w *writer) apply(ms ...Mutation) error { return w.applyFor(context.Background(), ms...) }

func (w *writer) applyFor(by context.Context, ms ...Mutation) error {
	return w.g.state.Write(by, func() error {
		for _, m := range ms {
			if err := m.apply(w.g); err != nil {
				return err
			}
		}
		return nil
	})
}

type Mutation interface {
	apply(g *graph) error
}
