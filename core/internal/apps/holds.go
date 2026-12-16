package apps

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

var ErrInUse = errors.New("a run that needs it running is using it")

type Holds struct{ dir string }

func HoldsDir(locks string) string { return filepath.Join(locks, "apps") }

func HoldsOf(locks, name string) Holds { return Holds{filepath.Join(HoldsDir(locks), name)} }

func ClosedApps(locks string) []string {
	entries, _ := os.ReadDir(HoldsDir(locks))
	var out []string
	for _, e := range entries {
		if _, err := os.Stat(HoldsOf(locks, e.Name()).record()); err == nil {
			out = append(out, e.Name())
		}
	}
	return out
}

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

func (h Holds) Record() (wasRunning, closed bool) {
	b, err := os.ReadFile(h.record())
	if err != nil {
		return false, false
	}
	return string(b) == wasRunningText, true
}

const wasRunningText = "was running"

func (h Holds) WriteRecord(wasRunning bool) error {
	text := "wasn't running"
	if wasRunning {
		text = wasRunningText
	}
	if err := os.MkdirAll(h.dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(h.record(), []byte(text), 0o600)
}

func (h Holds) ClearRecord() error {
	var errs []error
	for _, path := range []string{h.reopenFailure(), h.record()} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (h Holds) ReopenFailure() (why string, at time.Time, failed bool) {
	info, err := os.Stat(h.reopenFailure())
	if _, closed := h.Record(); err != nil || !closed {
		return "", time.Time{}, false
	}
	b, _ := os.ReadFile(h.reopenFailure())
	return string(b), info.ModTime(), true
}

func (h Holds) WriteReopenFailure(why string) error {
	return os.WriteFile(h.reopenFailure(), []byte(why), 0o600)
}

func (h Holds) record() string        { return filepath.Join(h.dir, "closed") }
func (h Holds) reopenFailure() string { return filepath.Join(h.dir, "reopen-failed") }
