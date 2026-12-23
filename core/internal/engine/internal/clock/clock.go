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
	Ticked *time.Time
	Back   *time.Time
	Behind map[string]time.Time
}

func (st State) UpTo(hook string) (time.Time, bool) {
	if at, behind := st.Behind[hook]; behind {
		return at, true
	}
	if st.Ticked == nil {
		return time.Time{}, false
	}
	return *st.Ticked, true
}

type Marks struct {
	Listening *occurrence.Listening `json:"listening,omitempty"`
	Expected  *time.Time            `json:"expected,omitempty"`
	Heard     *time.Time            `json:"heard,omitempty"`
}

type Hook struct {
	Name     string
	Trigger  occurrence.Trigger
	Hears    string
	On       bool
	Keep     time.Duration
	Parallel bool
	Busy     bool
	Skips    bool
	Blocked  bool
	Resumes  time.Time
	Marks    Marks
}

func (h Hook) handled(st State) time.Time {
	if at, ticked := st.UpTo(h.Name); ticked {
		return at
	}
	return h.Resumes
}

func (h Hook) listens() bool {
	return h.On && h.Trigger.Schedule != "" && h.Trigger.Schedule.Check() == nil
}

func (m *Marks) listening(h Hook, last, now time.Time) {
	from := last
	if h.Blocked {
		from = now
	}
	switch l := m.Listening; {
	case !h.listens():
		m.Listening = nil
	case l == nil || l.Schedule != h.Trigger.Schedule || h.Blocked && h.cameDue(last, now):
		m.Listening = &occurrence.Listening{Schedule: h.Trigger.Schedule, Since: from}
	}
}

func (h Hook) cameDue(since, now time.Time) bool {
	_, due := h.Trigger.Schedule.Latest(h.Name, since, now)
	return due
}

func (h Hook) due(occ occurrence.Actual) dispatch.Due {
	return dispatch.Due{Occurrence: occ, Staleness: h.Trigger.Staleness, Parallel: h.Parallel, Batch: h.Trigger.Batch}
}

type Missed struct {
	Due  dispatch.Due
	Late time.Duration
}

type Tick struct {
	State  State
	Marks  map[string]Marks
	NotRun map[string][]time.Time
	Due    []dispatch.Due
	Missed []Missed
}

func byTheWallClock(t time.Time) time.Time { return t.Round(0) }

func Ticked(st State, hooks []Hook, now time.Time) Tick {
	now = byTheWallClock(now)
	if st.Ticked == nil || now.Sub(*st.Ticked) > away {
		st.Back = &now
	}
	t := Tick{Marks: map[string]Marks{}, NotRun: map[string][]time.Time{}}
	behind := map[string]time.Time{}
	for _, h := range hooks {
		last := h.handled(st)
		m := h.Marks
		m.listening(h, last, now)
		if missed, ok := m.expected(h, st, now); ok {
			t.Due = append(t.Due, missed)
		}
		if m != (Marks{}) || h.Marks != (Marks{}) {
			t.Marks[h.Name] = m
		}
		switch {
		case !h.listens(), h.Blocked:
			continue
		case h.Busy:
			if !h.Skips {
				behind[h.Name] = last
			}
			continue
		}
		exp, ok := h.Trigger.Schedule.Latest(h.Name, last, now)
		if !ok {
			continue
		}
		if at := notRun(h, last, exp.At()); len(at) > 0 {
			t.NotRun[h.Name] = at
		}
		occ := exp.Act(occurrence.OnEvent)
		if late, stale := occ.Stale(now, h.Trigger.Staleness); stale {
			t.Missed = append(t.Missed, Missed{Due: h.due(occ), Late: late})
		} else {
			t.Due = append(t.Due, h.due(occ))
		}
	}
	t.State = State{Ticked: &now, Back: st.Back, Behind: behind}
	return t
}

func Heard(m Marks, hook string, e occurrence.Expectation, at time.Time) (Marks, bool) {
	at = byTheWallClock(at)
	if m.Heard != nil && !e.Opens(hook, *m.Heard, at) {
		return m, false
	}
	m.Heard = &at
	return m, true
}

func (m *Marks) expected(h Hook, st State, now time.Time) (dispatch.Due, bool) {
	e := h.Trigger.Expect
	switch {
	case !e.Set():
		m.Expected, m.Heard = nil, nil
		return dispatch.Due{}, false
	case !h.On:
		m.Expected = nil
		return dispatch.Due{}, false
	case m.Expected == nil:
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

func notRun(h Hook, since, latest time.Time) []time.Time {
	if h.Keep == 0 {
		return nil
	}
	var at []time.Time
	for e := range (occurrence.Listening{Schedule: h.Trigger.Schedule, Since: since}).Replay(h.Name, latest.Add(-time.Nanosecond)) {
		if at = append(at, e.At()); len(at) == runstatus.MaxGaps {
			break
		}
	}
	return at
}
