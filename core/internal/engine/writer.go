package engine

import (
	"context"
	"errors"
	"slices"
)

func (w *writer) apply(ms ...Mutation) error { return w.applyFor(context.Background(), ms...) }

func (w *writer) applyFor(by context.Context, ms ...Mutation) error {
	_, err := w.applies(by, false, ms)
	return err
}

func (w *writer) applyAndAwait(ctx context.Context, ms ...Mutation) error {
	heeded, err := w.applied(ctx, ms...)
	if err != nil {
		return err
	}
	return errors.Join(heeded(ctx), w.savesAtOnce(ms))
}

type savedAtOnce interface{ savedIn() (key string) }

func (w *writer) savesAtOnce(ms []Mutation) error {
	var errs []error
	for _, m := range ms {
		if s, is := m.(savedAtOnce); is {
			errs = append(errs, w.g.saveState(s.savedIn()))
		}
	}
	return errors.Join(errs...)
}

func (w *writer) applied(by context.Context, ms ...Mutation) (heeded func(context.Context) error, err error) {
	return w.applies(by, true, ms)
}

func (w *writer) applies(by context.Context, awaited bool, ms []Mutation) (heeded func(context.Context) error, err error) {
	w.goesFirst()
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
	if slices.ContainsFunc(said, func(c change) bool { return c.to != itsOwn }) {
		close(w.changed)
		w.changed = make(chan struct{})
	}
	if w.heard != nil {
		heeded = w.heard(by, said, awaited)
	}
	return heeded, err
}

func (w *writer) onceWritten(heard hears) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.heard = heard
}

func (w *writer) changes() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.changed
}

func (w *writer) says(c change) {
	w.saying.Lock()
	defer w.saying.Unlock()
	if !slices.Contains(w.said, c) {
		w.said = append(w.said, c)
	}
}

func (w *writer) goesFirst() {
	w.waiting.Add(1)
	w.mu.Lock()
	if w.waiting.Add(-1) == 0 {
		w.noneWaits.Broadcast()
	}
}

func (w *writer) betweenChanges(do func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for w.waiting.Load() > 0 {
		w.noneWaits.Wait()
	}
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
