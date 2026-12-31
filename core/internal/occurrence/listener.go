package occurrence

import (
	"slices"
	"time"
)

type Place struct {
	Listening *Listening  `json:"listening,omitempty"`
	Expected  *time.Time  `json:"expected,omitempty"`
	Missed    []time.Time `json:"missed,omitempty"`
	UpTo      time.Time   `json:"-"`
}

func (p Place) Kept() *Place {
	if p.Listening == nil && p.Expected == nil && len(p.Missed) == 0 {
		return nil
	}
	return &Place{Listening: p.Listening, Expected: p.Expected, Missed: p.Missed}
}

func (p *Place) StillOwes(hook string, at time.Time) bool {
	if on := p.Listening; on == nil {
		return false
	} else if _, comes := on.Schedule.Latest(hook, at.Add(-time.Second), at); !comes {
		return false
	}
	before := at.Add(-time.Second)
	p.Listening = &Listening{Schedule: p.Listening.Schedule, Since: Earlier(p.Listening.Since, before)}
	return true
}

func (p *Place) StillOwesThatNothingCame(missed Observed) bool {
	from, _ := missed.Data["from"].(string)
	opened, err := time.Parse(time.RFC3339, from)
	if err != nil || missed.Type != Missed {
		return false
	}
	if !slices.ContainsFunc(p.Missed, opened.Equal) {
		p.Missed = append(p.Missed, opened)
	}
	return true
}

func (p Place) Overdue(hook string, s Schedule, now time.Time, grace time.Duration) (time.Time, bool) {
	if p.Listening == nil || p.Listening.Schedule != s || p.Listening.Until != nil || p.UpTo.IsZero() {
		return time.Time{}, false
	}
	next, err := s.Next(hook, p.UpTo)
	return next.At(), err == nil && now.Sub(next.At()) > grace
}

type Listener struct {
	Name    string
	Trigger Trigger
	Stream  string
	Keeps   int
	Back    time.Time
	Listens func() bool
	Ran     func(since time.Time) time.Time
	Heard   func(opened time.Time) bool
	Owed    func(missed Observed) bool
}

func (l Listener) MovesOn(t Tick, p Place) Place {
	if t.ComesBack() {
		l.Back = t.At
	}
	return l.expecting(t, l.scheduled(t, p))
}

func (l Listener) scheduled(t Tick, p Place) Place {
	s := l.Trigger.Schedule
	listens := s != "" && s.Check() == nil && l.Listens()
	was := p.Listening
	if was != nil && was.Until == nil && (!listens || was.Schedule != s) {
		until := t.At
		if justStarted := p.UpTo.IsZero(); justStarted {
			until = t.Since
		}
		if p.Listening = nil; until.After(was.Since) {
			p.Listening = &Listening{Schedule: was.Schedule, Since: was.Since, Until: &until}
		}
	}
	since := t.Since
	if since.IsZero() {
		since = t.At
	}
	if on := p.Listening; on != nil {
		if on.Until == nil && t.At.Before(on.Since) {
			on = &Listening{Schedule: on.Schedule, Since: t.At}
			p.Listening, p.UpTo = on, t.At
		}
		p = l.heardUpTo(t.At, p)
		if on.Until == nil || len(l.Owes(p)) > 0 {
			return p
		}
		if on.Schedule != s && was == on {
			since = *on.Until
		}
	}
	if !listens {
		p.Listening, p.UpTo = nil, time.Time{}
		return p
	}
	p.Listening, p.UpTo = &Listening{Schedule: s, Since: since}, since
	return l.heardUpTo(t.At, p)
}

const keepsItsPlaceFor = 24 * time.Hour

func (l Listener) heardUpTo(now time.Time, p Place) Place {
	on := p.Listening
	if on.Until != nil {
		now = Earlier(now, *on.Until)
	}
	p.UpTo = Later(on.Since, Earlier(p.UpTo, now))
	if latest, comes := on.Schedule.Latest(l.Name, p.UpTo, now); comes {
		p.UpTo = latest.At()
	}
	if on.Until == nil && now.Sub(on.Since) > keepsItsPlaceFor {
		since := now
		if len(l.Owes(p)) > 0 {
			since = l.Ran(on.Since)
		}
		if since.After(on.Since) {
			p.Listening = &Listening{Schedule: on.Schedule, Since: since}
			p.UpTo = Later(p.UpTo, since)
		}
	}
	return p
}

func (l Listener) Owes(p Place) (times []time.Time) {
	if p.Listening == nil || !p.UpTo.After(p.Listening.Since) {
		return nil
	}
	owed := Listening{Schedule: p.Listening.Schedule, Since: l.Ran(p.Listening.Since)}
	for t := range owed.due(p.UpTo) {
		if times = append(times, t); len(times) >= l.Keeps {
			break
		}
	}
	slices.Reverse(times)
	return times
}

func (l Listener) expecting(t Tick, p Place) Place {
	var missed []time.Time
	for _, opened := range p.Missed {
		if l.Owed(l.missed(opened)) {
			missed = append(missed, opened)
		}
	}
	e, listens := l.Trigger.Expect, l.Listens()
	switch {
	case !e.Set() || !listens:
		p.Expected = nil
	case p.Expected == nil:
		p.Expected = &t.At
	case p.Expected.After(t.At):
		p.Expected = &t.At
	default:
		if opened, closed := e.Closed(l.Name, *p.Expected, l.Back, t.At.Add(-inFlight)); closed {
			if p.Expected = &opened; !l.Heard(opened) && l.Owed(l.missed(opened)) {
				missed = append(missed, opened)
			}
		}
	}
	p.Missed = missed[max(0, len(missed)-MaxBatch):]
	return p
}

func (l Listener) missed(opened time.Time) Observed {
	return l.Trigger.Expect.MissedEvent(l.Stream, opened)
}

func (l Listener) NothingCame(p Place) (missed []Observed) {
	for _, opened := range p.Missed {
		missed = append(missed, l.missed(opened))
	}
	return missed
}
