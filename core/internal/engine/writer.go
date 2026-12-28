package engine

import (
	"context"
	"slices"
)

func (w *writer) apply(ms ...Mutation) error { return w.applyFor(context.Background(), ms...) }

func (w *writer) applyFor(by context.Context, ms ...Mutation) error {
	_, err := w.applied(by, ms...)
	return err
}

func (w *writer) applyAndAwait(ctx context.Context, ms ...Mutation) error {
	heeded, err := w.applied(ctx, ms...)
	if err != nil {
		return err
	}
	return heeded(ctx)
}

func (w *writer) applied(by context.Context, ms ...Mutation) (heeded func(context.Context) error, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, m := range ms {
		if err = m.apply(w.g); err != nil {
			break
		}
	}
	heeded = func(context.Context) error { return nil }
	said := w.whatsSaid()
	if len(said) == 0 {
		return heeded, err
	}
	for _, c := range said {
		w.wakes(c.piece)
		if c.to.hearsOfAnyChange() {
			w.wakes(anyPart)
		}
	}
	if w.heard != nil {
		heeded = w.heard(by, said)
	}
	return heeded, err
}

func (w *writer) onceWritten(heard hears) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.heard = heard
}

func (w *writer) changes() <-chan struct{} { return w.changesTo(anyPart) }

func (w *writer) changesTo(piece string) <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.changed[piece] == nil {
		w.changed[piece] = make(chan struct{})
	}
	return w.changed[piece]
}

func (w *writer) wakes(followers string) {
	if next := w.changed[followers]; next != nil {
		close(next)
		delete(w.changed, followers)
	}
}

func (w *writer) says(c change) {
	w.saying.Lock()
	defer w.saying.Unlock()
	if !slices.Contains(w.said, c) {
		w.said = append(w.said, c)
	}
}

func (w *writer) betweenChanges(do func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	do()
}

func (w *writer) whatsSaid() []change {
	w.saying.Lock()
	defer w.saying.Unlock()
	said := w.said
	w.said = nil
	return said
}

type Mutation interface {
	apply(g *graph) error
}

func (w *writer) eachChange(ctx context.Context, do func() error) error {
	for {
		changed := w.changes()
		if err := do(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		}
	}
}
