package clock

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	TickInterval = 30 * time.Second
	away         = 2 * TickInterval
	inFlight     = 10 * time.Second
)

type State struct {
	Ticked *time.Time `json:"ticked,omitempty"`
	Back   *time.Time `json:"back,omitempty"`
}

type Marks struct {
	Expected  *time.Time            `json:"expected,omitempty"`
	Heard     *time.Time            `json:"heard,omitempty"`
	Listening *occurrence.Listening `json:"listening,omitempty"`
}

func (m Marks) Unexpected() Marks {
	m.Expected, m.Heard = nil, nil
	return m
}

type Hook struct {
	Name     string
	Trigger  occurrence.Trigger
	Hears    string
	On       bool
	Keep     time.Duration
	Parallel bool
	Busy     bool
	Newest   *runstatus.Run
	Marks    Marks
}

func (h Hook) handled(st State, now time.Time) time.Time {
	if st.Ticked == nil {
		return h.Trigger.FreshSince(now)
	}
	from := *st.Ticked
	if r := h.Newest; r != nil && r.FinishedAt != nil && !r.FinishedAt.Before(from) {
		at := r.StartedAt
		if r.For != nil {
			at = *r.For
		}
		if at.Before(from) {
			from = at
		}
	}
	return from
}

func (h Hook) due(occ occurrence.Actual) dispatch.Due {
	return dispatch.Due{Occurrence: occ, Staleness: h.Trigger.Staleness, Parallel: h.Parallel, Batch: h.Trigger.Batch}
}

type Missed struct {
	Due  dispatch.Due
	Late time.Duration
}

type Tick struct {
	State   State
	Marks   map[string]Marks
	CameDue map[string][]time.Time
	Due     []dispatch.Due
	Missed  []Missed
}

func Ticked(st State, hooks []Hook, now time.Time) Tick {
	if st.Ticked == nil || now.Sub(*st.Ticked) > away {
		st.Back = &now
	}
	t := Tick{Marks: map[string]Marks{}, CameDue: map[string][]time.Time{}}
	for _, h := range hooks {
		last := h.handled(st, now)
		m := h.Marks
		wasOn := m.listeningOn(h)
		m.listen(h, now)
		if missed, ok := m.expected(h, st, now); ok {
			t.Due = append(t.Due, missed)
		}
		if m != (Marks{}) || h.Marks != (Marks{}) {
			t.Marks[h.Name] = m
		}
		sched := h.Trigger.Schedule
		switch {
		case sched == "":
			continue
		case !h.On:
			if at := cameDue(h, last, now); wasOn && len(at) > 0 {
				t.CameDue[h.Name] = at
			}
			continue
		case h.Busy, sched.Check() != nil:
			continue
		}
		exp, ok := sched.Latest(h.Name, last, now)
		if !ok {
			continue
		}
		if at := cameDue(h, last, exp.At()); len(at) > 0 {
			t.CameDue[h.Name] = at
		}
		occ := exp.Act(occurrence.OnEvent)
		if late, stale := occ.Stale(now, h.Trigger.Staleness); stale {
			t.Missed = append(t.Missed, Missed{Due: h.due(occ), Late: late})
		} else {
			t.Due = append(t.Due, h.due(occ))
		}
	}
	st.Ticked = &now
	t.State = st
	return t
}

func Heard(m Marks, hook string, e occurrence.Expectation, at time.Time) (Marks, bool) {
	if m.Heard != nil && !e.Opens(hook, *m.Heard, at) {
		return m, false
	}
	m.Heard = &at
	return m, true
}

func (m *Marks) expected(h Hook, st State, now time.Time) (dispatch.Due, bool) {
	e := h.Trigger.Expect
	if !e.Set() {
		*m = m.Unexpected()
		return dispatch.Due{}, false
	}
	if !h.On || m.Expected == nil {
		m.Expected = &now
		return dispatch.Due{}, false
	}
	var back time.Time
	if st.Back != nil {
		back = *st.Back
	}
	opened, ok := e.Closed(h.Name, *m.Expected, back, now.Add(-inFlight))
	if !ok {
		return dispatch.Due{}, false
	}
	m.Expected = &opened
	if m.Heard != nil && !m.Heard.Before(opened) {
		return dispatch.Due{}, false
	}
	return h.due(occurrence.Of(h.Name, occurrence.OnEvent, e.MissedEvent(h.Hears, opened, now))), true
}

func cameDue(h Hook, since, latest time.Time) []time.Time {
	if h.Keep == 0 {
		return nil
	}
	var at []time.Time
	for e := range (occurrence.Listening{Schedule: h.Trigger.Schedule, Since: since}).Replay(h.Name, latest) {
		if at = append(at, e.At()); len(at) == runstatus.MaxGaps {
			break
		}
	}
	return at
}

func (m Marks) listeningOn(h Hook) bool {
	l := m.Listening
	return l != nil && l.Schedule == h.Trigger.Schedule && (len(l.Off) == 0 || !l.Off[len(l.Off)-1].To.IsZero())
}

func (m *Marks) listen(h Hook, now time.Time) {
	l := m.Listening
	if l == nil || l.Schedule != h.Trigger.Schedule || h.Keep == 0 {
		m.Listening = nil
		if h.On && h.Keep > 0 {
			m.Listening = &occurrence.Listening{Schedule: h.Trigger.Schedule, Since: now.Add(-time.Nanosecond)}
		}
		return
	}
	c := *l
	c.Off = append([]occurrence.Span(nil), l.Off...)
	c.Turn(h.On, now)
	c.Forget(now.Add(-h.Keep))
	m.Listening = &c
}
