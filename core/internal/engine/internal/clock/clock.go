package clock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const (
	TickInterval = 30 * time.Second
	away         = 2 * TickInterval
	inFlight     = 10 * time.Second
)

type Hook struct {
	Name     string
	Trigger  occurrence.Trigger
	Hears    string
	On       bool
	Keep     time.Duration
	Parallel bool
}

func (h Hook) due(occ occurrence.Actual) dispatch.Due {
	return dispatch.Due{Occurrence: occ, Staleness: h.Trigger.Staleness, Parallel: h.Parallel, Batch: h.Trigger.Batch}
}

type Clock struct {
	StatePath string
	Disp      *dispatch.Dispatcher
	CameDue   func(hook string, at []time.Time)
	mu        sync.Mutex
}

func (c *Clock) Tick(ctx context.Context, hooks []Hook, now time.Time) error {
	due, err := c.tick(hooks, now)
	if err != nil {
		return err
	}
	c.Disp.SubmitAll(ctx, due)
	return nil
}

func (c *Clock) tick(hooks []Hook, now time.Time) ([]dispatch.Due, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st, err := load(c.StatePath)
	if err != nil {
		return nil, err
	}
	if st.Ticked == nil || now.Sub(*st.Ticked) > away {
		st.Back = &now
	}
	st.forgetExpectations(hooks)
	var due []dispatch.Due
	for _, h := range hooks {
		st.listen(h, now)
		if missed, ok := st.expected(h, now); ok {
			due = append(due, missed)
		}
		sched := h.Trigger.Schedule
		switch {
		case sched == "":
			continue
		case !h.On:
			st.handled(h.Name, now)
			continue
		case c.Disp.Busy(h.Name), sched.Check() != nil:
			continue
		}
		last, seen := st.lastHandled(h.Name)
		if !seen {
			last = h.Trigger.FreshSince(now)
			st.handled(h.Name, last)
		}
		exp, ok := sched.Latest(h.Name, last, now)
		if !ok {
			continue
		}
		st.handled(h.Name, exp.At())
		c.cameDue(h, last, exp.At())
		occ := exp.Act(occurrence.OnEvent)
		if late, stale := occ.Stale(now, h.Trigger.Staleness); stale {
			c.Disp.Missed(h.due(occ), late)
		} else {
			due = append(due, h.due(occ))
		}
	}
	st.Ticked = &now
	return due, atomicfile.WriteJSON(c.StatePath, st)
}

func (c *Clock) Heard(hook string, e occurrence.Expectation, at time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	st, err := load(c.StatePath)
	if err != nil {
		return err
	}
	if heard, ok := st.at(hook, heardKey); ok && !e.Opens(hook, heard, at) {
		return nil
	}
	st.mark(hook, heardKey, at)
	return atomicfile.WriteJSON(c.StatePath, st)
}

const (
	expectedKey = "expected"
	heardKey    = "heard"
)

func (st *state) expected(h Hook, now time.Time) (dispatch.Due, bool) {
	e := h.Trigger.Expect
	if !e.Set() {
		delete(st.Hooks[h.Name], expectedKey)
		delete(st.Hooks[h.Name], heardKey)
		return dispatch.Due{}, false
	}
	since, seen := st.at(h.Name, expectedKey)
	if !h.On || !seen {
		st.mark(h.Name, expectedKey, now)
		return dispatch.Due{}, false
	}
	var back time.Time
	if st.Back != nil {
		back = *st.Back
	}
	opened, ok := e.Closed(h.Name, since, back, now.Add(-inFlight))
	if !ok {
		return dispatch.Due{}, false
	}
	st.mark(h.Name, expectedKey, opened)
	if heard, _ := st.at(h.Name, heardKey); !heard.Before(opened) {
		return dispatch.Due{}, false
	}
	return h.due(occurrence.Of(h.Name, occurrence.OnEvent, e.MissedEvent(h.Hears, opened, now))), true
}

func (st *state) forgetExpectations(ticked []Hook) {
	for name, keys := range st.Hooks {
		if !slices.ContainsFunc(ticked, func(h Hook) bool { return h.Name == name }) {
			delete(keys, expectedKey)
			delete(keys, heardKey)
		}
		if len(keys) == 0 {
			delete(st.Hooks, name)
		}
	}
}

func (c *Clock) cameDue(h Hook, since, latest time.Time) {
	if c.CameDue == nil || h.Keep == 0 {
		return
	}
	var at []time.Time
	for e := range (occurrence.Listening{Schedule: h.Trigger.Schedule, Since: since}).Replay(h.Name, latest) {
		if at = append(at, e.At()); len(at) == runstatus.MaxGaps {
			break
		}
	}
	if len(at) > 0 {
		c.CameDue(h.Name, at)
	}
}

func Ticked(statePath string) (*time.Time, error) {
	st, err := load(statePath)
	if err != nil {
		return nil, err
	}
	return st.Ticked, nil
}

func Listening(statePath, hook string) (occurrence.Listening, bool, error) {
	st, err := load(statePath)
	if err != nil || st.On[hook] == nil {
		return occurrence.Listening{}, false, err
	}
	return *st.On[hook], true, nil
}

const stateVersion = 2

type state struct {
	Version int                              `json:"version"`
	Ticked  *time.Time                       `json:"ticked,omitempty"`
	Back    *time.Time                       `json:"back,omitempty"`
	Hooks   map[string]map[string]string     `json:"routines"`
	On      map[string]*occurrence.Listening `json:"on,omitempty"`
}

func (st *state) listen(h Hook, now time.Time) {
	l := st.On[h.Name]
	if l == nil || l.Schedule != h.Trigger.Schedule || h.Keep == 0 {
		delete(st.On, h.Name)
		if h.On && h.Keep > 0 {
			st.On[h.Name] = &occurrence.Listening{Schedule: h.Trigger.Schedule, Since: now.Add(-time.Nanosecond)}
		}
		return
	}
	l.Turn(h.On, now)
	l.Forget(now.Add(-h.Keep))
}

func (st *state) lastHandled(hook string) (time.Time, bool) {
	return st.at(hook, occurrence.StoredClock)
}

func (st *state) handled(hook string, t time.Time) { st.mark(hook, occurrence.StoredClock, t) }

func (st *state) at(hook, key string) (time.Time, bool) {
	v, ok := st.Hooks[hook][key]
	if !ok {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	return t, err == nil
}

func (st *state) mark(hook, key string, t time.Time) {
	if st.Hooks[hook] == nil {
		st.Hooks[hook] = map[string]string{}
	}
	st.Hooks[hook][key] = t.Format(time.RFC3339Nano)
}

func load(path string) (*state, error) {
	st := &state{Version: stateVersion, Hooks: map[string]map[string]string{}, On: map[string]*occurrence.Listening{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if st.Version != stateVersion {
		return nil, fmt.Errorf("%s: unknown state version %d", path, st.Version)
	}
	if st.Hooks == nil {
		st.Hooks = map[string]map[string]string{}
	}
	if st.On == nil {
		st.On = map[string]*occurrence.Listening{}
	}
	return st, nil
}
