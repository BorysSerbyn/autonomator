package engine

import (
	"sync"
	"time"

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
	s, err := j.live.judge(j.latest, now, validUntilAfter(j.latest, now))
	if s != nil {
		j.latest = s
		j.announce()
	}
	return s, err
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
	s = runstatus.Next(was, s, now, validUntilAfter(latest, now))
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

func (j *judging) apply(a *App, c StateChange) error {
	if err := applyHere(a, c); err != nil {
		return err
	}
	if _, err := j.judge(); err != nil {
		logf("run status: %v", err)
	}
	return nil
}

func (j *judging) heartbeat(validUntil time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.latest != nil {
		j.latest = j.latest.Until(validUntil)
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
