package apps

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
)

var ErrInUse = errors.New("a run that needs it running is using it")

type Claims struct {
	guard   chan struct{}
	mu      sync.Mutex
	using   int
	holders map[string]bool
}

func NewClaims() *Claims { return &Claims{guard: make(chan struct{}, 1), holders: map[string]bool{}} }

func (c *Claims) TryGuard() (func(), bool) {
	select {
	case c.guard <- struct{}{}:
		return func() { <-c.guard }, true
	default:
		return nil, false
	}
}

func (c *Claims) Guard(ctx context.Context) (func(), error) {
	select {
	case c.guard <- struct{}{}:
		return func() { <-c.guard }, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

func (c *Claims) Use() func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.using++
	return sync.OnceFunc(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.using--
	})
}

func (c *Claims) Hold(by string) (func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.using > 0 {
		return nil, ErrInUse
	}
	c.holders[by] = true
	return sync.OnceFunc(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.holders, by)
	}), nil
}

func (c *Claims) Holders() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Sorted(maps.Keys(c.holders))
}
