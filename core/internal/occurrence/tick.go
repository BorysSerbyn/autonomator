package occurrence

import "time"

const (
	TickEvery = 30 * time.Second
	away      = 2 * TickEvery
	inFlight  = 10 * time.Second
)

type Tick struct {
	Since time.Time
	At    time.Time
}

func (t Tick) ComesBack() bool { return t.Since.IsZero() || t.At.Sub(t.Since) > away }

func (s Schedule) Within(hook string, t Tick) (Expected, bool) { return s.Latest(hook, t.Since, t.At) }
