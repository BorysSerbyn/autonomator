package engine

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"time"
)

type followable interface {
	follow(ctx context.Context, args map[string]any, send func(part any, why error) error) error
}

type followed[V comparable, Q, Part any] struct {
	now    func() (V, error)
	part   func(V, Q) (Part, error)
	pace   time.Duration
	newest func() (is V, next <-chan struct{})
	mu     sync.Mutex
	last   V
	next   chan struct{}
}

func followedAs[V comparable, Q, Part any](now func() (V, error), part func(V, Q) (Part, error)) *followed[V, Q, Part] {
	f := &followed[V, Q, Part]{now: now, part: part, next: make(chan struct{})}
	f.newest = f.shown
	return f
}

func (g *graph) followedAsState[V comparable, Q, Part any](piece string, now func() (V, error), part func(V, Q) (Part, error)) *followed[V, Q, Part] {
	return &followed[V, Q, Part]{now: now, part: part, newest: func() (is V, next <-chan struct{}) { return is, g.writer.changesTo(piece) }}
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

type message[Part any] struct {
	is  Part
	why string
}

func (f *followed[V, Q, Part]) partOf(is V, which Q) (to message[Part], err error) {
	var none V
	if is == none {
		if is, err = f.now(); err != nil || is == none {
			return to, err
		}
	}
	to.is, err = f.part(is, which)
	return to, err
}

func (f *followed[V, Q, Part]) follow(ctx context.Context, args map[string]any, send func(part any, why error) error) error {
	which := argsOf[Q](args)
	var last message[Part]
	for {
		is, next := f.newest()
		now, why := f.partOf(is, which)
		if why != nil {
			now = message[Part]{why: why.Error()}
		}
		if !reflect.DeepEqual(now, last) {
			if err := send(now.is, why); err != nil {
				return err
			}
			last = now
			select {
			case <-ctx.Done():
			case <-time.After(f.pace):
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
