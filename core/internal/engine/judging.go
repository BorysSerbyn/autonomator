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
	latest  judged
	own     judged
	changed chan struct{}
}

type judged struct {
	problems, all         *runstatus.Status
	problemsBody, allBody []byte
}

func (j judged) of(d runstatus.Detail) *runstatus.Status {
	if d == runstatus.DetailAll {
		return j.all
	}
	return j.problems
}

func (j judged) next(s *runstatus.Status, now, until time.Time) judged {
	problems := *s
	problems.Nodes = nil
	j.problems, j.problemsBody = next(j.problems, j.problemsBody, &problems, now, until)
	j.all, j.allBody = next(j.all, j.allBody, s, now, until)
	j.all.ValidUntil = nil
	return j
}

func newJudging(live *graph, ready <-chan struct{}) *judging {
	return &judging{live: live, ready: ready, changed: make(chan struct{})}
}

func (j *judging) judge() (*runstatus.Status, error) {
	j.mu.Lock()
	asked := j.begun
	j.mu.Unlock()
	j.turn.Lock()
	defer j.turn.Unlock()
	j.mu.Lock()
	if j.ended > asked {
		defer j.mu.Unlock()
		return j.latest.problems, nil
	}
	j.mu.Unlock()
	return j.judgeValid(time.Time{})
}

func (j *judging) ticked(now time.Time) (*runstatus.Status, error) {
	j.turn.Lock()
	defer j.turn.Unlock()
	return j.judgeValid(now.Add(HeartbeatTTL))
}

func (j *judging) judgeValid(until time.Time) (*runstatus.Status, error) {
	j.mu.Lock()
	j.begun++
	j.mu.Unlock()
	now := time.Now()
	ss, err := j.live.statuses(now, StatusQuery{Detail: runstatus.DetailAll}, StatusQuery{Own: true, Detail: runstatus.DetailAll})
	if err != nil {
		return nil, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if until.IsZero() {
		until = validUntilAfter(j.latest.problems, now)
	}
	j.latest, j.own = j.latest.next(ss[0], now, until), j.own.next(ss[1], now, until)
	j.ended = j.begun
	j.announce()
	return j.latest.problems, nil
}

func (j *judging) view(v StatusQuery, was *runstatus.Status) (*runstatus.Status, error) {
	if v.kept() {
		if was == nil {
			if _, err := j.judge(); err != nil {
				return nil, err
			}
		}
		return j.kept(v.Own).of(v.normal().Detail), nil
	}
	now := time.Now()
	s, err := j.live.status(now, v)
	if err != nil {
		return nil, err
	}
	s, _ = next(was, bodyOf(was), s, now, validUntilAfter(j.kept(false).problems, now))
	if v.Detail == runstatus.DetailAll || v.Detail == runstatus.DetailGraph {
		s.ValidUntil = nil
	}
	return s, nil
}

func (j *judging) kept(own bool) judged {
	j.mu.Lock()
	defer j.mu.Unlock()
	if own {
		return j.own
	}
	return j.latest
}

func next(was *runstatus.Status, wasBody []byte, s *runstatus.Status, now, validUntil time.Time) (*runstatus.Status, []byte) {
	body := bodyOf(s)
	s.UpdatedAt = now
	if was != nil && bytes.Equal(body, wasBody) {
		s.UpdatedAt = was.UpdatedAt
	}
	s.ValidUntil = &validUntil
	return s, body
}

func bodyOf(s *runstatus.Status) []byte {
	if s == nil {
		return nil
	}
	c := *s
	c.UpdatedAt, c.ValidUntil = time.Time{}, nil
	b, _ := json.Marshal(c)
	return b
}

func validUntilAfter(latest *runstatus.Status, now time.Time) time.Time {
	if latest != nil && latest.ValidUntil != nil {
		return *latest.ValidUntil
	}
	return now.Add(HeartbeatTTL)
}

func (j *judging) announce() {
	close(j.changed)
	j.changed = make(chan struct{})
}

func (j *judging) now() (*runstatus.Status, <-chan struct{}) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.latest.problems, j.changed
}

func (j *judging) changes() <-chan struct{} {
	_, changed := j.now()
	return changed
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
	var was *runstatus.Snapshot
	return j.each(ctx, StatusQuery{Detail: runstatus.DetailAll}.normal(), changes(func(st *runstatus.Status) error {
		is := runstatus.SnapshotOf(st)
		defer func() { was = is }()
		return events.Emit("status", statusChange{Was: was, Is: is})
	}))
}

func (j *judging) appEventLines(ctx context.Context, cursor string, w io.Writer) error {
	return appevents.Print(w, cursor, time.Now(), func(heard func(appevents.Heard) error) error {
		return j.each(ctx, StatusQuery{Own: true, Detail: runstatus.DetailAll}, func(st *runstatus.Status) error {
			return heard(appevents.Heard{Status: runstatus.SnapshotOf(st), Notifications: j.live.notifyTool().notices().Kept()})
		})
	})
}
