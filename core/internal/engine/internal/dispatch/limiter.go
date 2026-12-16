package dispatch

import (
	"sync"
	"time"
)

type Admission int

const (
	Admit Admission = iota
	OverRate
	Pause
)

type Limiter struct {
	Window  time.Duration
	Factor  int
	Started func(name string, since time.Time) []time.Time

	mu       sync.Mutex
	attempts map[string][]time.Time
	started  map[string][]time.Time
}

func (l *Limiter) Admit(name string, rate int, now time.Time) (adm Admission, n int) {
	if rate == 0 {
		return Admit, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.attempts == nil {
		l.attempts, l.started = map[string][]time.Time{}, map[string][]time.Time{}
	}
	recent := func(ts []time.Time) []time.Time {
		kept := ts[:0]
		for _, t := range ts {
			if now.Sub(t) < l.Window {
				kept = append(kept, t)
			}
		}
		return kept
	}
	if _, seen := l.started[name]; !seen && l.Started != nil {
		l.started[name] = l.Started(name, now.Add(-l.Window))
	}
	l.attempts[name] = append(recent(l.attempts[name]), now)
	n = len(l.attempts[name])
	if n > l.Factor*rate {
		l.attempts[name], l.started[name] = nil, nil
		return Pause, n
	}
	l.started[name] = recent(l.started[name])
	if len(l.started[name]) >= rate {
		return OverRate, n
	}
	l.started[name] = append(l.started[name], now)
	return Admit, n
}
