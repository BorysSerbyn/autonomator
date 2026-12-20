package engine

import "sync"

type walkReads struct {
	mu   sync.Mutex
	read map[any]readOnce
}

type readOnce struct {
	v   any
	err error
}

func (a *App) startWalk() (done func()) {
	r := &walkReads{read: map[any]readOnce{}}
	a.walk.Store(r)
	return func() { a.walk.CompareAndSwap(r, nil) }
}

func once[T any](a *App, key any, read func() (T, error)) (T, error) {
	r := a.walk.Load()
	if r == nil {
		return read()
	}
	r.mu.Lock()
	got, ok := r.read[key]
	r.mu.Unlock()
	if !ok {
		v, err := read()
		got = readOnce{v, err}
		r.mu.Lock()
		r.read[key] = got
		r.mu.Unlock()
	}
	v, _ := got.v.(T)
	return v, got.err
}
