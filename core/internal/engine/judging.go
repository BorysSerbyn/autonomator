package engine

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type judging struct {
	mu      sync.Mutex
	live    *graph
	ready   <-chan struct{}
	latest  *runstatus.Status
	own     *runstatus.Status
	changed chan struct{}
}

func newJudging(live *graph, ready <-chan struct{}) *judging {
	return &judging{live: live, ready: ready, changed: make(chan struct{})}
}

func (j *judging) judge() (*runstatus.Status, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	ss, err := j.live.statuses(now, StatusQuery{}, StatusQuery{Own: true})
	if err != nil {
		return nil, err
	}
	until := validUntilAfter(j.latest, now)
	j.latest, j.own = next(j.latest, ss[0], now, until), next(j.own, ss[1], now, until)
	j.announce()
	return j.latest, nil
}

func (j *judging) view(v StatusQuery, was *runstatus.Status) (*runstatus.Status, error) {
	if v.kept() {
		if was == nil {
			if _, err := j.judge(); err != nil {
				return nil, err
			}
		}
		return j.kept(v.Own), nil
	}
	now := time.Now()
	s, err := j.live.status(now, v)
	if err != nil {
		return nil, err
	}
	s = next(was, s, now, validUntilAfter(j.kept(false), now))
	if v.Detail == runstatus.DetailAll {
		s.ValidUntil = nil
	}
	return s, nil
}

func (j *judging) kept(own bool) *runstatus.Status {
	j.mu.Lock()
	defer j.mu.Unlock()
	if own {
		return j.own
	}
	return j.latest
}

func next(was, s *runstatus.Status, now, validUntil time.Time) *runstatus.Status {
	if was == nil {
		was = &runstatus.Status{}
	}
	s.UpdatedAt, s.ValidUntil = was.UpdatedAt, was.ValidUntil
	before, _ := json.Marshal(was)
	if after, _ := json.Marshal(s); string(before) != string(after) {
		s.UpdatedAt = now
	}
	s.ValidUntil = &validUntil
	return s
}

func validUntilAfter(latest *runstatus.Status, now time.Time) time.Time {
	if latest != nil && latest.ValidUntil != nil {
		return *latest.ValidUntil
	}
	return now.Add(HeartbeatTTL)
}

func (j *judging) heartbeat(validUntil time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.latest != nil {
		j.latest, j.own = renewed(j.latest, validUntil), renewed(j.own, validUntil)
		j.announce()
	}
}

func renewed(s *runstatus.Status, validUntil time.Time) *runstatus.Status {
	c := *s
	c.ValidUntil = &validUntil
	return &c
}

func (j *judging) announce() {
	close(j.changed)
	j.changed = make(chan struct{})
}

func (j *judging) now() (*runstatus.Status, <-chan struct{}) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.latest, j.changed
}

func (j *judging) each(ctx context.Context, v StatusQuery, each func(*runstatus.Status) error) error {
	select {
	case <-ctx.Done():
		return nil
	case <-j.ready:
	}
	var sent *runstatus.Status
	for {
		_, changed := j.now()
		if st, err := j.view(v, sent); err == nil && st != nil {
			if err := each(st); err != nil {
				return err
			}
			sent = st
		}
		select {
		case <-ctx.Done():
			return nil
		case <-changed:
		}
	}
}

func (j *judging) statusLines(ctx context.Context, _ string, w io.Writer) error {
	events := streams.NewEmitter(w)
	return j.each(ctx, StatusQuery{Detail: runstatus.DetailAll}.normal(), changes(func(st *runstatus.Status) error { return events.Emit("status", st) }))
}

const appEventsSlack = time.Hour

type appEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	At   string `json:"at"`
	Data any    `json:"data"`
}

type healthChange struct {
	Health  runstatus.Health   `json:"health"`
	Reasons []runstatus.Reason `json:"reasons"`
}

func (j *judging) appEventLines(ctx context.Context, cursor string, w io.Writer) error {
	out := json.NewEncoder(w)
	at := func(t time.Time) error { return out.Encode(map[string]string{"cursor": t.Format(time.RFC3339Nano)}) }
	after, err := time.Parse(time.RFC3339Nano, cursor)
	first := err != nil
	if first {
		after = time.Now()
		if err := at(after); err != nil {
			return err
		}
	}
	newest, printed := after, map[string]bool{}
	for _, n := range j.live.top().own().Notifications {
		printed[n.ID] = first || n.At.Before(after.Add(-appEventsSlack))
	}
	var health runstatus.Health
	return j.each(ctx, StatusQuery{Own: true}, func(st *runstatus.Status) error {
		for _, n := range j.live.top().own().Notifications {
			if printed[n.ID] {
				continue
			}
			printed[n.ID] = true
			if err := out.Encode(appEvent{ID: n.ID, Type: "notification", At: n.At.Format(time.RFC3339Nano), Data: n}); err != nil {
				return err
			}
			if n.At.After(newest) {
				newest = n.At
				if err := at(newest); err != nil {
					return err
				}
			}
		}
		if was := health; st.Health != was {
			health = st.Health
			if was != "" {
				changed := st.UpdatedAt.Format(time.RFC3339Nano)
				return out.Encode(appEvent{ID: "status:" + changed, Type: "status", At: changed, Data: healthChange{Health: health, Reasons: st.Reasons}})
			}
		}
		return nil
	})
}
