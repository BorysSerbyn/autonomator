package secrets

import (
	"errors"
	"sync"
	"sync/atomic"
)

type Remembered struct {
	Store
	on   atomic.Bool
	mu   sync.Mutex
	read map[string]reading
}

type reading struct {
	value string
	err   error
}

func Remember(s Store) *Remembered { return &Remembered{Store: s, read: map[string]reading{}} }

func (r *Remembered) Start() { r.on.Store(true) }

func (r *Remembered) Forget() {
	r.mu.Lock()
	clear(r.read)
	r.mu.Unlock()
}

func (r *Remembered) Get(key string) (string, error) {
	if !r.on.Load() {
		return r.Store.Get(key)
	}
	r.mu.Lock()
	got, ok := r.read[key]
	r.mu.Unlock()
	if ok {
		return got.value, got.err
	}
	v, err := r.Store.Get(key)
	if err == nil || errors.Is(err, ErrNotFound) {
		r.mu.Lock()
		r.read[key] = reading{v, err}
		r.mu.Unlock()
	}
	return v, err
}

func (r *Remembered) Set(key, value string) error {
	defer r.Forget()
	return r.Store.Set(key, value)
}

func (r *Remembered) Delete(key string) error {
	defer r.Forget()
	return r.Store.Delete(key)
}
