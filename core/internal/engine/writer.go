package engine

import (
	"context"
)

func (w *writer) apply(ms ...Mutation) error {
	_, err := w.applied(ms)
	return err
}

func (w *writer) applyAndAwait(ctx context.Context, ms ...Mutation) error {
	heeded, err := w.applied(ms)
	if err != nil || heeded == nil {
		return err
	}
	return heeded(ctx)
}

func (w *writer) applied(ms []Mutation) (heeded func(context.Context) error, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, m := range ms {
		if err = m.apply(w.g); err != nil {
			break
		}
	}
	said := w.whatsSaid()
	if len(said) == 0 {
		return nil, err
	}
	close(w.changed)
	w.changed = make(chan struct{})
	if w.heard != nil {
		heeded = w.heard(said)
	}
	return heeded, err
}

func (w *writer) onceWritten(heard func(said []change) (heeded func(context.Context) error)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.heard = heard
}

func (w *writer) changes() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.changed
}
