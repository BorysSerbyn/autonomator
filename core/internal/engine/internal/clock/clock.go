package clock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
)

type Routine struct {
	Name     string
	Trigger  occurrence.Trigger
	On       bool
	Keep     time.Duration
	Parallel bool
}

func (h Routine) due(occ occurrence.Actual) dispatch.Due {
	return dispatch.Due{Occurrence: occ, Staleness: h.Trigger.Staleness, Parallel: h.Parallel, Batch: h.Trigger.Batch}
}

type Clock struct {
	StatePath string
	Disp      *dispatch.Dispatcher
}

func (c *Clock) Tick(ctx context.Context, routines []Routine, now time.Time) error {
	st, err := load(c.StatePath)
	if err != nil {
		return err
	}
	var due []dispatch.Due
	for _, h := range routines {
		st.listen(h, now)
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
		occ := exp.Act(occurrence.OnEvent)
		if late, stale := occ.Stale(now, h.Trigger.Staleness); stale {
			c.Disp.Missed(h.due(occ), late)
		} else {
			due = append(due, h.due(occ))
		}
	}
	if err := atomicfile.WriteJSON(c.StatePath, st); err != nil {
		return err
	}
	c.Disp.SubmitAll(ctx, due)
	return nil
}

func Listening(statePath, routine string) (occurrence.Listening, bool, error) {
	st, err := load(statePath)
	if err != nil || st.On[routine] == nil {
		return occurrence.Listening{}, false, err
	}
	return *st.On[routine], true, nil
}

const stateVersion = 2

type state struct {
	Version  int                              `json:"version"`
	Routines map[string]map[string]string     `json:"routines"`
	On       map[string]*occurrence.Listening `json:"on,omitempty"`
}

func (st *state) listen(h Routine, now time.Time) {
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

func (st *state) lastHandled(routine string) (time.Time, bool) {
	v, ok := st.Routines[routine][occurrence.StoredClock]
	if !ok {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	return t, err == nil
}

func (st *state) handled(routine string, t time.Time) {
	if st.Routines[routine] == nil {
		st.Routines[routine] = map[string]string{}
	}
	st.Routines[routine][occurrence.StoredClock] = t.Format(time.RFC3339Nano)
}

func load(path string) (*state, error) {
	st := &state{Version: stateVersion, Routines: map[string]map[string]string{}, On: map[string]*occurrence.Listening{}}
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
	if st.Routines == nil {
		st.Routines = map[string]map[string]string{}
	}
	if st.On == nil {
		st.On = map[string]*occurrence.Listening{}
	}
	return st, nil
}
