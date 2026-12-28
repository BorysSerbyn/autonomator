package engine

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

type followable interface {
	asked(args map[string]any) (any, error)
	follow(ctx context.Context, args map[string]any, send func(part any) error) error
}

type followed[V comparable, Q, Part any] struct {
	now  func() (V, error)
	part func(V, Q) (Part, error)
	pace time.Duration
	mu   sync.Mutex
	last V
	next chan struct{}
}

func followedAs[V comparable, Q, Part any](now func() (V, error), part func(V, Q) (Part, error)) *followed[V, Q, Part] {
	return &followed[V, Q, Part]{now: now, part: part, next: make(chan struct{})}
}

func (f *followed[V, Q, Part]) shows(is V) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.last = is
	close(f.next)
	f.next = make(chan struct{})
}

func (f *followed[V, Q, Part]) shown() (is V, next <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last, f.next
}

func (f *followed[V, Q, Part]) partNow(which Q) (part Part, err error) {
	is, err := f.now()
	if err != nil {
		return part, err
	}
	return f.part(is, which)
}

func (f *followed[V, Q, Part]) asked(args map[string]any) (any, error) {
	return f.partNow(argsOf[Q](args))
}

func (f *followed[V, Q, Part]) follow(ctx context.Context, args map[string]any, send func(part any) error) error {
	var none V
	which := argsOf[Q](args)
	for {
		is, next := f.shown()
		if is != none {
			if part, err := f.part(is, which); err == nil {
				if err := send(part); err != nil {
					return err
				}
				select {
				case <-ctx.Done():
				case <-time.After(f.pace):
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-next:
		}
	}
}

func allOfIt[V any](is V, _ struct{}) (V, error) { return is, nil }

func argsOf[Q any](args map[string]any) (q Q) {
	if raw, err := json.Marshal(args); err == nil {
		_ = json.Unmarshal(raw, &q)
	}
	return q
}

func argsFor(q any) (args map[string]any) {
	if raw, err := json.Marshal(q); err == nil {
		_ = json.Unmarshal(raw, &args)
	}
	return args
}
