package auth

import (
	"maps"
	"sync"
	"time"
)

// Backoff slows failed sign-ins from an address: after 5 in a row, each wait
// doubles from 1 second up to 5 minutes.
type Backoff struct {
	now  func() time.Time
	mu   sync.Mutex
	byIP map[string]failures
}

type failures struct {
	count       int
	last, until time.Time
}

const (
	freeFailures = 5
	firstWait    = time.Second
	longestWait  = 5 * time.Minute
)

// NewBackoff is a backoff with no failures.
func NewBackoff() *Backoff { return &Backoff{now: time.Now, byIP: map[string]failures{}} }

// Wait is how long addr must wait before trying again (0: it may now).
func (b *Backoff) Wait(addr string) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return max(b.byIP[addr].until.Sub(b.now()), 0)
}

// Failed counts a failure from addr.
func (b *Backoff) Failed(addr string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	maps.DeleteFunc(b.byIP, func(_ string, f failures) bool { return now.Sub(f.last) > 24*time.Hour && !now.Before(f.until) })
	f := b.byIP[addr]
	f.count, f.last = f.count+1, now
	if n := f.count - freeFailures; n >= 0 {
		f.until = now.Add(min(firstWait<<min(n, 20), longestWait))
	}
	b.byIP[addr] = f
}

// Succeeded clears addr's failures.
func (b *Backoff) Succeeded(addr string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.byIP, addr)
}
