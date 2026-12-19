package engine

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type judging struct {
	mu      sync.Mutex
	live    *graph
	latest  *runstatus.Status
	own     *runstatus.Status
	changed chan struct{}
}

func newJudging(live *graph) *judging {
	return &judging{live: live, changed: make(chan struct{})}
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

func (j *judging) handOver() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.announce()
}

func (j *judging) now() (*runstatus.Status, <-chan struct{}) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.latest, j.changed
}
