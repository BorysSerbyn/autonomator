package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

type judging struct {
	turn    sync.Mutex
	mu      sync.Mutex
	live    *graph
	ready   <-chan struct{}
	begun   int
	ended   int
	at      time.Time
	due     bool
	rested  *time.Timer
	latest  keptSnapshot
	own     keptSnapshot
	changed chan struct{}
}

type keptSnapshot struct {
	snap  *runstatus.Snapshot
	body  []byte
	until time.Time
}

func (j keptSnapshot) next(s *runstatus.Snapshot, until time.Time) keptSnapshot {
	undated := *s
	undated.UpdatedAt = time.Time{}
	body, _ := json.Marshal(undated)
	if j.snap != nil && bytes.Equal(body, j.body) {
		s = j.snap
	}
	return keptSnapshot{snap: s, body: body, until: until}
}

func newJudging(live *graph, ready <-chan struct{}) *judging {
	j := &judging{live: live, ready: ready, changed: make(chan struct{}), rested: time.NewTimer(restBetweenJudgements)}
	j.rested.Stop()
	return j
}

func (j *judging) judge() error {
	j.mu.Lock()
	asked := j.begun
	j.mu.Unlock()
	j.turn.Lock()
	defer j.turn.Unlock()
	j.mu.Lock()
	if j.ended > asked {
		j.mu.Unlock()
		return nil
	}
	j.mu.Unlock()
	return j.judgeValid(time.Time{})
}

const restBetweenJudgements = 100 * time.Millisecond

func (j *judging) judgeOnceRested() {
	j.mu.Lock()
	left := restBetweenJudgements - time.Since(j.at)
	waits := j.due
	j.due = waits || left > 0
	j.mu.Unlock()
	switch {
	case waits:
	case left > 0:
		j.rested.Reset(left)
	default:
		j.judgeDue()
	}
}

func (j *judging) judgeDue() {
	j.mu.Lock()
	j.due = false
	j.mu.Unlock()
	if err := j.judge(); err != nil {
		logf("run status: %v", err)
	}
}

func (j *judging) ticked(now time.Time) error {
	j.turn.Lock()
	defer j.turn.Unlock()
	return j.judgeValid(now.Add(HeartbeatTTL))
}

func (j *judging) judgeValid(until time.Time) error {
	j.mu.Lock()
	j.begun++
	j.at = time.Now()
	j.mu.Unlock()
	now := time.Now()
	ss, err := j.live.snapshots(now, StatusQuery{}, StatusQuery{Own: true})
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if until.IsZero() {
		until = j.validUntil(now)
	}
	j.latest, j.own = j.latest.next(ss[0], until), j.own.next(ss[1], until)
	j.ended = j.begun
	j.announce()
	return nil
}

func (j *judging) validUntil(now time.Time) time.Time {
	if j.latest.snap != nil {
		return j.latest.until
	}
	return now.Add(HeartbeatTTL)
}

func (j *judging) view(v StatusQuery, was *runstatus.Status) (*runstatus.Status, error) {
	v = v.normal()
	var kept keptSnapshot
	if v.Head == "" {
		if was == nil {
			if err := j.judge(); err != nil {
				return nil, err
			}
		}
		kept = j.kept(v.Own)
	} else {
		now := time.Now()
		snap, err := j.live.snapshot(now, v)
		if err != nil {
			return nil, err
		}
		j.mu.Lock()
		kept = keptSnapshot{snap: snap, until: j.validUntil(now)}
		j.mu.Unlock()
	}
	s := kept.snap.Status
	if v.Detail == runstatus.DetailMinimum {
		s.Nodes = s.Nodes[:1]
	}
	if was != nil && bytes.Equal(bodyOf(&s), bodyOf(was)) {
		s.UpdatedAt = was.UpdatedAt
	}
	if v.Detail != runstatus.DetailGraph {
		s.ValidUntil = &kept.until
	}
	return &s, nil
}

func (j *judging) kept(own bool) keptSnapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	if own {
		return j.own
	}
	return j.latest
}

func bodyOf(s *runstatus.Status) []byte {
	c := *s
	c.UpdatedAt, c.ValidUntil = time.Time{}, nil
	b, _ := json.Marshal(c)
	return b
}

func (j *judging) announce() {
	close(j.changed)
	j.changed = make(chan struct{})
}

func (j *judging) changes() <-chan struct{} {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.changed
}

func (j *judging) each(ctx context.Context, v StatusQuery, each func(*runstatus.Status) error) error {
	var sent *runstatus.Status
	return j.whenJudged(ctx, func() error {
		st, err := j.view(v, sent)
		if err != nil {
			return nil
		}
		sent = st
		return each(st)
	})
}

func (j *judging) whenJudged(ctx context.Context, do func() error) error {
	select {
	case <-ctx.Done():
		return nil
	case <-j.ready:
	}
	for {
		changed := j.changes()
		if err := do(); err != nil {
			return err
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
	var was *runstatus.Snapshot
	return j.whenJudged(ctx, func() error {
		is := j.kept(false).snap
		if is == was {
			return nil
		}
		defer func() { was = is }()
		return events.Emit("status", statusChange{Was: was, Is: is})
	})
}

func (j *judging) appEventLines(ctx context.Context, cursor string, w io.Writer) error {
	return appevents.Print(w, cursor, time.Now(), func(heard func(appevents.Heard) error) error {
		return j.whenJudged(ctx, func() error {
			if st := j.kept(true).snap; st != nil {
				return heard(appevents.Heard{Status: st, Notifications: announced(j.live.notifyTool().notices().Kept())})
			}
			return nil
		})
	})
}
