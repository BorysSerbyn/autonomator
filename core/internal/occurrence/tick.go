package occurrence

import "time"

const (
	TickEvery = 30 * time.Second
	away      = 2 * TickEvery
	inFlight  = 10 * time.Second
)

const Ticked = "tick"

type Tick struct {
	Since time.Time
	At    time.Time
}

func (t Tick) Data() map[string]any {
	return map[string]any{"since": t.Since.Format(time.RFC3339Nano), "at": t.At.Format(time.RFC3339Nano)}
}

func TickOf(ev Observed) (Tick, bool) {
	if ev.Type != Ticked {
		return Tick{}, false
	}
	at := func(key string) (time.Time, error) {
		s, _ := ev.Data[key].(string)
		t, err := time.Parse(time.RFC3339Nano, s)
		if t.IsZero() {
			return time.Time{}, err
		}
		return t.Local(), err
	}
	since, unread := at("since")
	now, err := at("at")
	return Tick{Since: since, At: now}, unread == nil && err == nil
}

func (t Tick) comesBack() bool { return t.Since.IsZero() || t.At.Sub(t.Since) > away }

func (s Schedule) Within(hook string, t Tick) (Expected, bool) { return s.Latest(hook, t.Since, t.At) }
