package occurrence

import "time"

type Place struct {
	Listening *Listening `json:"listening,omitempty"`
	Expected  *time.Time `json:"expected,omitempty"`
	Heard     *time.Time `json:"heard,omitempty"`
	UpTo      time.Time  `json:"-"`
	Back      time.Time  `json:"-"`
}

func (p Place) Kept() *Place {
	if p.Listening == nil && p.Expected == nil && p.Heard == nil {
		return nil
	}
	return &Place{Listening: p.Listening, Expected: p.Expected, Heard: p.Heard}
}

func (p Place) at(s Schedule, since time.Time) Place {
	p.Listening, p.UpTo = &Listening{Schedule: s, Since: since}, time.Time{}
	return p
}

func (p Place) nowhere() Place {
	p.Listening, p.UpTo = nil, time.Time{}
	return p
}

func (p Place) resumed(from func(since time.Time) time.Time) Place {
	if p.UpTo.IsZero() {
		p.UpTo = from(p.Listening.Since)
	}
	return p
}

func (p Place) PastItsRuns(resumes func(since time.Time) time.Time) Place {
	if p.Listening != nil {
		p.Listening = &Listening{Schedule: p.Listening.Schedule, Since: p.resumed(resumes).UpTo}
	}
	return p
}

func (p Place) ComesAgain(s Schedule, at time.Time) bool {
	return p.Listening != nil && p.Listening.Schedule == s && at.After(p.Listening.Since)
}

func (p Place) Overdue(hook string, s Schedule, now time.Time, grace time.Duration) (time.Time, bool) {
	if p.Listening == nil || p.Listening.Schedule != s || p.UpTo.IsZero() {
		return time.Time{}, false
	}
	next, err := s.Next(hook, p.UpTo)
	return next.At(), err == nil && now.Sub(next.At()) > grace
}

func (p Place) Heeds(hook string, e Expectation, at time.Time) Place {
	at = at.Round(0)
	if p.Heard == nil || e.Opens(hook, *p.Heard, at) {
		p.Heard = &at
	}
	return p
}

type Standing int

const (
	Off Standing = iota
	Held
	Ready
)

type Listener struct {
	Name     string
	Trigger  Trigger
	Stream   string
	Standing func() Standing
	Resumes  func(since time.Time) time.Time
	Recorded func(missed Observed, opened time.Time) bool
	Keeps    int
}

func (l Listener) Hears(t Tick, p Place) (is Place, due Actual, passed []time.Time) {
	p, missed := l.expecting(t, p)
	if p, due, passed = l.scheduled(t, p); due.Empty() {
		due = missed
	}
	return p, due, passed
}

func (l Listener) scheduled(t Tick, p Place) (is Place, due Actual, passed []time.Time) {
	s := l.Trigger.Schedule
	switch {
	case s == "" || s.Check() != nil:
		return p.nowhere(), Actual{}, nil
	case p.Listening == nil || p.Listening.Schedule != s:
		if l.Standing() == Off {
			return p.nowhere(), Actual{}, nil
		}
		if p = p.at(s, t.Since); t.Since.IsZero() {
			p = p.at(s, t.At)
		}
	}
	if p = p.resumed(l.Resumes); p.UpTo.After(t.At) {
		p.UpTo = t.At
	}
	latest, comes := s.Latest(l.Name, p.UpTo, t.At)
	if !comes {
		return p, Actual{}, nil
	}
	switch l.Standing() {
	case Off:
		return p.nowhere(), Actual{}, nil
	case Held:
		passed = l.passed(p.UpTo, t.At)
		p = p.at(s, t.At)
		p.UpTo = t.At
		return p, Actual{}, passed
	}
	return p, latest.Act(OnEvent), nil
}

func (l Listener) FiledTime(at time.Time, p Place) (is Place, passed []time.Time) {
	if p.Listening == nil || p.Listening.Schedule != l.Trigger.Schedule {
		return p, nil
	}
	if p = p.resumed(l.Resumes); !at.After(p.UpTo) {
		return p, nil
	}
	passed = l.passed(p.UpTo, at.Add(-time.Nanosecond))
	p.UpTo = at
	return p, passed
}

func (p Place) FiledEvents(evs []Observed) Place {
	for _, e := range evs {
		if opened, missed := e.windowMissed(); missed && p.Expected != nil && opened.After(*p.Expected) {
			p.Expected = &opened
		}
	}
	return p
}

func (l Listener) passed(since, until time.Time) []time.Time {
	var at []time.Time
	for t := range (Listening{Schedule: l.Trigger.Schedule, Since: since}).due(until) {
		if len(at) == l.Keeps {
			break
		}
		at = append(at, t)
	}
	return at
}

func (l Listener) expecting(t Tick, p Place) (Place, Actual) {
	e := l.Trigger.Expect
	if !e.Set() {
		p.Expected, p.Heard, p.Back = nil, nil, time.Time{}
		return p, Actual{}
	}
	if t.comesBack() {
		p.Back = t.At
	}
	switch {
	case l.Standing() != Ready:
		p.Expected = nil
		return p, Actual{}
	case p.Expected == nil:
		p.Expected = &t.At
		return p, Actual{}
	}
	opened, closed := e.Closed(l.Name, *p.Expected, p.Back, t.At.Add(-inFlight))
	if !closed {
		return p, Actual{}
	}
	missed := e.MissedEvent(l.Stream, opened, t.At)
	if p.Heard != nil && !p.Heard.Before(opened) || l.Recorded(missed, opened) {
		p.Expected = &opened
		return p, Actual{}
	}
	return p, Of(l.Name, OnEvent, missed)
}
