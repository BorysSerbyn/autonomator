package engine

import (
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type judging struct {
	mu      sync.Mutex
	live    *graph
	latest  *runstatus.Status
	changed chan struct{}
}

func newJudging(live *graph) *judging {
	return &judging{live: live, changed: make(chan struct{})}
}

func (j *judging) judge() (*runstatus.Status, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	s, err := j.live.status(now, StatusQuery{})
	if err != nil {
		return nil, err
	}
	j.latest = statustree.Next(j.latest, s, now, validUntilAfter(j.latest, now))
	j.announce()
	return j.latest, nil
}

func (j *judging) view(v StatusQuery, was *runstatus.Status) (*runstatus.Status, error) {
	if v.whole() {
		if was == nil {
			return j.judge()
		}
		s, _ := j.now()
		return s, nil
	}
	now := time.Now()
	s, err := j.live.status(now, v)
	if err != nil {
		return nil, err
	}
	latest, _ := j.now()
	s = statustree.Next(was, s, now, validUntilAfter(latest, now))
	if v.Detail == runstatus.DetailAll {
		s.ValidUntil = nil
	}
	return s, nil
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
		renewed := *j.latest
		renewed.ValidUntil = &validUntil
		j.latest = &renewed
		j.announce()
	}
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
