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
	ready   chan struct{}
	once    sync.Once
}

func newJudging(live *graph) *judging {
	return &judging{live: live, changed: make(chan struct{}), ready: make(chan struct{})}
}

func (j *judging) judge(note bool) (*runstatus.Status, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	var s *runstatus.Status
	var err error
	if note {
		s, err = j.live.judge(j.latest, now, now.Add(HeartbeatTTL))
	} else if s, err = j.live.status(now, appQuery); err == nil {
		s = runstatus.Next(j.latest, s, now, now.Add(HeartbeatTTL))
	}
	if s != nil {
		j.latest = s
		j.announce()
	}
	return s, err
}

func (j *judging) view(v StatusQuery, was *runstatus.Status) (*runstatus.Status, error) {
	if v.normal() == appQuery {
		if was == nil {
			return j.judge(false)
		}
		s, _ := j.now()
		return s, nil
	}
	now := time.Now()
	s, err := j.live.status(now, v)
	if err != nil {
		return nil, err
	}
	validUntil := now.Add(HeartbeatTTL)
	if latest, _ := j.now(); latest != nil && latest.ValidUntil != nil {
		validUntil = *latest.ValidUntil
	}
	s = runstatus.Next(was, s, now, validUntil)
	if v.Detail == runstatus.DetailAll {
		s.ValidUntil = nil
	}
	return s, nil
}

func (j *judging) apply(a *App, c StateChange) error {
	if err := applyHere(a, c); err != nil {
		return err
	}
	if _, err := j.judge(true); err != nil {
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

func (j *judging) started() { j.once.Do(func() { close(j.ready) }) }
