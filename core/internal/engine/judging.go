package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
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
	latest  keptSnapshot
	own     keptSnapshot
	judged  reporters.Judged
	changed chan struct{}
}

type keptSnapshot struct {
	snap        *runstatus.Snapshot
	nodes, rest []byte
	since       time.Time
	until       time.Time
}

func (j keptSnapshot) next(s *runstatus.Snapshot, until time.Time) keptSnapshot {
	kept := keptSnapshot{snap: s, since: s.UpdatedAt, until: until}
	kept.nodes, _ = json.Marshal(s.Nodes)
	kept.rest, _ = json.Marshal([]any{s.Held, s.Rows})
	if j.snap != nil && bytes.Equal(kept.nodes, j.nodes) {
		kept.since = j.since
		if bytes.Equal(kept.rest, j.rest) {
			kept.snap = j.snap
		}
	}
	return kept
}

type encodedStatus struct {
	runstatus.Status
	Nodes json.RawMessage `json:"nodes"`
}

func (j keptSnapshot) status(d runstatus.Detail) *encodedStatus {
	s := &encodedStatus{Status: runstatus.Status{SchemaVersion: j.snap.SchemaVersion, UpdatedAt: j.since}, Nodes: j.nodes}
	if !d.Drawn() {
		s.ValidUntil = &j.until
	}
	return s
}

func newJudging(live *graph, ready <-chan struct{}) *judging {
	return &judging{live: live, ready: ready, changed: make(chan struct{})}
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

func (j *judging) ticked(now time.Time) error {
	j.turn.Lock()
	defer j.turn.Unlock()
	return j.judgeValid(now.Add(HeartbeatTTL))
}

func (j *judging) judgeValid(until time.Time) error {
	j.mu.Lock()
	j.begun++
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
	j.judged.Add(j.latest.snap)
	j.ended = j.begun
	j.announce()
	return nil
}

func (j *judging) untold(reporter string) []reporters.Change {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.judged.Untold(reporter)
}

func (j *judging) validUntil(now time.Time) time.Time {
	if j.latest.snap != nil {
		return j.latest.until
	}
	return now.Add(HeartbeatTTL)
}

func (j *judging) view(v StatusQuery) (*encodedStatus, error) {
	if v.Head == "" {
		if err := j.judge(); err != nil {
			return nil, err
		}
	}
	kept, err := j.shown(v, keptSnapshot{})
	if err != nil {
		return nil, err
	}
	return kept.status(v.Detail), nil
}

func (j *judging) shown(v StatusQuery, was keptSnapshot) (keptSnapshot, error) {
	kept, now := j.kept(v.Own), time.Now()
	if v.Head == "" && v.Detail != runstatus.DetailMinimum {
		return kept, nil
	}
	part := &runstatus.Snapshot{}
	if v.Head == "" {
		part.Status, part.UpdatedAt = kept.snap.Status, kept.since
	} else {
		snap, err := j.live.snapshot(now, v)
		if err != nil {
			return kept, err
		}
		part.Status = snap.Status
	}
	if v.Detail == runstatus.DetailMinimum {
		part.Nodes = part.Nodes[:1]
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return was.next(part, j.validUntil(now)), nil
}

func (j *judging) kept(own bool) keptSnapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	if own {
		return j.own
	}
	return j.latest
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

func (j *judging) each(ctx context.Context, v StatusQuery, each func(*encodedStatus) error) error {
	var sent keptSnapshot
	return j.whenJudged(ctx, func() error {
		is, err := j.shown(v, sent)
		if err != nil {
			return nil
		}
		sent = is
		return each(is.status(v.Detail))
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
		was = is
		return events.Emit("status", nil)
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
