// Package secrets stores secrets (credentials, OAuth tokens) behind an interface,
// with a per-OS Default (macOS: Keychain). Callers never pick a backend themselves.
package secrets

import (
	"errors"
	"maps"
	"slices"
	"sync"
)

// encodedPrefix marks values written by the OS stores' Set. Values stored by
// hand (e.g. via `security add-generic-password`) have no prefix and are
// returned as-is.
const encodedPrefix = "b64:"

// ErrNotFound is returned when a secret does not exist.
var ErrNotFound = errors.New("secret not found")

// Lookup reads an optional secret: stored is false when there's none, and err
// is only for a store that can't be read (a locked Keychain or keyring, no
// Secret Service), which must never look like "not stored".
func Lookup(s Store, key string) (value string, stored bool, err error) {
	v, err := s.Get(key)
	switch {
	case errors.Is(err, ErrNotFound):
		return "", false, nil
	case err != nil:
		return "", false, err
	}
	return v, true, nil
}

// Store reads and writes secrets by key.
type Store interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// Lister is a Store that can list its keys: every OS's store can.
type Lister interface {
	Keys() ([]string, error)
}

// MoveResult is what Move did: the keys moved, and those left where they
// were, each with why.
type MoveResult struct {
	Moved []string
	Left  map[string]error
}

// Move moves every secret from one store to another (a former service
// name's to the app's): each is written to the new store, read back, and
// only then deleted from the old one, so a failure loses nothing and running
// it again carries on. A key the new store has already keeps its value
// there (it was written since), and the old one's is dropped.
func Move(from, to Store) (MoveResult, error) {
	res := MoveResult{Left: map[string]error{}}
	l, ok := from.(Lister)
	if !ok {
		return res, errors.New("this secrets store can't list its keys")
	}
	keys, err := l.Keys()
	if err != nil {
		return res, err
	}
	for _, key := range keys {
		if err := move1(from, to, key); err != nil {
			res.Left[key] = err
			continue
		}
		res.Moved = append(res.Moved, key)
	}
	return res, nil
}

func move1(from, to Store, key string) error {
	v, err := from.Get(key)
	if errors.Is(err, ErrNotFound) {
		return nil // gone since it was listed
	}
	if err != nil {
		return err
	}
	if _, there, err := Lookup(to, key); err != nil {
		return err
	} else if !there {
		if err := to.Set(key, v); err != nil {
			return err
		}
		if got, err := to.Get(key); err != nil {
			return err
		} else if got != v {
			return errors.New("it reads back differently from the new store")
		}
	}
	return from.Delete(key)
}

// Memory is an in-memory Store, for tests.
type Memory struct {
	mu sync.Mutex
	m  map[string]string
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory { return &Memory{m: map[string]string{}} }

// Get implements Store.
func (s *Memory) Get(key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

// Set implements Store.
func (s *Memory) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = value
	return nil
}

// Keys implements Lister, sorted.
func (s *Memory) Keys() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.m)), nil
}

// Delete implements Store.
func (s *Memory) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}
