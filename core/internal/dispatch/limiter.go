package dispatch

import (
	"sync"
	"time"
)

// Admission is what happens to a target's run that's due to start.
type Admission int

const (
	// Admit is admission: it starts.
	Admit Admission = iota
	// OverRate is refusal: it already started its rate of runs in the window.
	OverRate
	// Pause is a pause: it was due more than Factor times its rate in the window (a
	// loop): it's to be paused.
	Pause
)

// Limiter counts each target's runs due to start in a sliding window
// against its rate. The zero value is ready but for Window and Factor.
type Limiter struct {
	Window time.Duration
	Factor int

	mu       sync.Mutex
	attempts map[string][]time.Time
	started  map[string][]time.Time
}

// Admit counts a run of name due to start at now against rate; n is how
// many were due in the window, this one included.
func (l *Limiter) Admit(name string, rate int, now time.Time) (adm Admission, n int) {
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
