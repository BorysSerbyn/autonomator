package occurrence

import "time"

type Place struct {
	Listening *Listening `json:"listening,omitempty"`
	Expected  *time.Time `json:"expected,omitempty"`
	Heard     *time.Time `json:"heard,omitempty"`
	UpTo      time.Time  `json:"-"`
	Behind    time.Time  `json:"-"`
	Back      time.Time  `json:"-"`
}

func (p Place) Kept() *Place {
	if p.Listening == nil && p.Expected == nil && p.Heard == nil {
		return nil
	}
	return &Place{Listening: p.Listening, Expected: p.Expected, Heard: p.Heard}
}

func (p Place) from() time.Time {
	if !p.Behind.IsZero() {
		return p.Behind
	}
	return p.UpTo
}

func (p Place) at(s Schedule, upTo time.Time) Place {
	p.Listening, p.UpTo, p.Behind = &Listening{Schedule: s, Since: upTo}, upTo, time.Time{}
	return p
}

func (p Place) nowhere() Place {
	p.Listening, p.UpTo, p.Behind = nil, time.Time{}, time.Time{}
	return p
}

func (p Place) resumed(at func() time.Time) Place {
	if p.UpTo.IsZero() {
		p.UpTo = at()
	}
	return p
}

func (p Place) PastItsRuns(resumes func() time.Time) Place {
	if p.Listening != nil {
		p.Listening = &Listening{Schedule: p.Listening.Schedule, Since: p.resumed(resumes).from()}
	}
	return p
}

func (p Place) Overdue(hook string, s Schedule, now time.Time, grace time.Duration) (time.Time, bool) {
	if p.Listening == nil || p.Listening.Schedule != s || p.UpTo.IsZero() {
		return time.Time{}, false
	}
	next, err := s.Next(hook, p.UpTo)
	return next.At(), err == nil && now.Sub(next.At()) > grace
}

func (p Place) Heeds(hook string, e Expectation, at time.Time) (Place, bool) {
	at = at.Round(0)
	if p.Heard != nil && !e.Opens(hook, *p.Heard, at) {
		return p, false
	}
	p.Heard = &at
	return p, true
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
	Resumes  func() time.Time
	Busy     bool
	Keeps    int
}

type CameDue struct {
	Due    []Actual
	NotRun []time.Time
}

func (l Listener) Hears(t Tick, p Place) (Place, CameDue) {
	var came CameDue
	return l.scheduled(t, l.expecting(t, p, &came), &came), came
}

func (l Listener) scheduled(t Tick, p Place, came *CameDue) Place {
	s := l.Trigger.Schedule
	switch {
	case s == "" || s.Check() != nil:
		return p.nowhere()
	case p.Listening == nil || p.Listening.Schedule != s:
		if l.Standing() == Off {
			return p.nowhere()
		}
		if p = p.at(s, t.Since); t.Since.IsZero() {
			return p.at(s, t.At)
		}
	}
	p = p.resumed(l.Resumes)
	if p.UpTo.After(t.At) {
		p.UpTo, p.Behind = t.At, time.Time{}
	}
	from := p.from()
	latest, due := s.Latest(l.Name, from, t.At)
	if !due {
		return p
	}
	switch standing := l.Standing(); {
	case standing == Off:
		return p.nowhere()
	case standing == Held:
		return p.at(s, t.At)
	case l.Busy:
		p.Behind = from
		if _, again := s.Latest(l.Name, p.UpTo, t.At); again {
			p.UpTo = t.At
		}
		return p
	}
	came.Due = append(came.Due, latest.Act(OnEvent))
	came.NotRun = l.passed(from, latest.At())
	p.UpTo, p.Behind = t.At, time.Time{}
	return p
}

func (l Listener) passed(since, latest time.Time) []time.Time {
	var at []time.Time
	for t := range (Listening{Schedule: l.Trigger.Schedule, Since: since}).due(latest.Add(-time.Nanosecond)) {
		if len(at) == l.Keeps {
			break
		}
		at = append(at, t)
	}
	return at
}

func (l Listener) expecting(t Tick, p Place, came *CameDue) Place {
	e := l.Trigger.Expect
	if !e.Set() {
		p.Expected, p.Heard, p.Back = nil, nil, time.Time{}
		return p
	}
	if t.comesBack() {
		p.Back = t.At
	}
	switch {
	case l.Standing() != Ready:
		p.Expected = nil
		return p
	case p.Expected == nil:
		p.Expected = &t.At
		return p
	}
	opened, closed := e.Closed(l.Name, *p.Expected, p.Back, t.At.Add(-inFlight))
	if !closed {
		return p
	}
	p.Expected = &opened
	if p.Heard == nil || p.Heard.Before(opened) {
		came.Due = append(came.Due, Of(l.Name, OnEvent, e.MissedEvent(l.Stream, opened, t.At)))
	}
	return p
}
