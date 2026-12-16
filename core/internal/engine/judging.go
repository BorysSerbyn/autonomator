package engine

import (
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type judging struct {
	mu      sync.Mutex
	reload  func() (*App, error)
	live    *graph
	latest  *runstatus.Status
	changed chan struct{}
	ready   chan struct{}
	once    sync.Once
}

func newJudging(reload func() (*App, error), live *graph) *judging {
	return &judging{reload: reload, live: live, changed: make(chan struct{}), ready: make(chan struct{})}
}

func (j *judging) judge(note bool) (*runstatus.Status, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	cur, err := j.reload()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var s *runstatus.Status
	if note {
		s, err = cur.judge(j.live, j.latest, now, now.Add(HeartbeatTTL))
	} else if s, _, err = cur.status(j.live.reload(cur), now); err == nil {
		s = runstatus.Next(j.latest, s, now, now.Add(HeartbeatTTL))
	}
	if s != nil {
		j.latest = s
		j.announce()
	}
	return s, err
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
