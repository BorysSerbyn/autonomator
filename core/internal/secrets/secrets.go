package secrets

import (
	"errors"
	"sync"
)

const encodedPrefix = "b64:"

var ErrNotFound = errors.New("secret not found")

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

func LookupAny(s Store, keys ...string) (value string, stored bool, err error) {
	for _, k := range keys {
		if v, ok, err := Lookup(s, k); err != nil || ok {
			return v, ok, err
		}
	}
	return "", false, nil
}

type Store interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

type Memory struct {
	mu sync.Mutex
	m  map[string]string
}

func NewMemory() *Memory { return &Memory{m: map[string]string{}} }

func (s *Memory) Get(key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (s *Memory) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = value
	return nil
}

func (s *Memory) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}
