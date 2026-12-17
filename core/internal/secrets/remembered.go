package secrets

import (
	"errors"
	"sync"
)

type Remembered struct {
	Store
	mu   sync.Mutex
	read map[string]reading
}

type reading struct {
	value string
	err   error
}

func Remember(s Store) *Remembered { return &Remembered{Store: s, read: map[string]reading{}} }

func ReadAgain(s Store) {
	if r, ok := s.(*Remembered); ok {
		r.forget()
	}
}

func (r *Remembered) forget() {
	r.mu.Lock()
	clear(r.read)
	r.mu.Unlock()
}

func (r *Remembered) Get(key string) (string, error) {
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
	defer r.forget()
	return r.Store.Set(key, value)
}

func (r *Remembered) Delete(key string) error {
	defer r.forget()
	return r.Store.Delete(key)
}
