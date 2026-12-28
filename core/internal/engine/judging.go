package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/appevents"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type judging struct {
	mu      sync.Mutex
	live    *graph
	ready   <-chan struct{}
	status  snapshotStream[statusSnapshot]
	own     statusSnapshot
	until   time.Time
	changed chan struct{}
}

type encodedStatus struct {
	runstatus.Status
	Nodes json.RawMessage `json:"nodes"`
}

func (j *judging) encoded(is statusSnapshot, d runstatus.Detail) *encodedStatus {
	s := &encodedStatus{Status: is.snap.Status, Nodes: is.nodes}
	if !d.Drawn() {
		s.ValidUntil = new(j.validUntil(time.Now()))
	}
	return s
}

func newJudging(live *graph, ready <-chan struct{}) *judging {
	j := &judging{live: live, ready: ready, status: snapshotStream[statusSnapshot]{name: theStatus, says: live.pushed}, changed: make(chan struct{})}
	live.worksOutTheStatusBy(j.judge)
	return j
}

func (j *judging) judgeInTurn(ctx context.Context) error {
	err := j.live.disp.Awaiting(context.Background(), statusChanged())(ctx)
	if errors.Is(err, dispatch.ErrDropped) && j.status.last().snap != nil {
		return nil
	}
	return err
}

func (j *judging) judge() error {
	now := time.Now()
	ss, err := j.live.snapshots(now, StatusQuery{}, StatusQuery{Own: true})
	if err != nil {
		return err
	}
	j.status.puts(j.status.last().next(ss[0]))
	j.mu.Lock()
	defer j.mu.Unlock()
	if ticked := j.live.lastTick(now); ticked != nil {
		j.until = ticked.Add(HeartbeatTTL)
	} else if j.until.IsZero() {
		j.until = now.Add(HeartbeatTTL)
	}
	j.own = j.own.next(ss[1])
	j.announce()
	return nil
}

func (j *judging) lastTaken(now time.Time) occurrence.Observed {
	return j.status.taken(statusSnapshot{}, now)
}

func (j *judging) validUntil(now time.Time) time.Time {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.until.IsZero() {
		return now.Add(HeartbeatTTL)
	}
	return j.until
}

func (j *judging) judgedNow(ctx context.Context, v StatusQuery) (*encodedStatus, error) {
	if v.Head == "" {
		if err := j.judgeInTurn(ctx); err != nil {
			return nil, err
		}
	}
	snap, err := j.snapshotFor(v, statusSnapshot{})
	if err != nil {
		return nil, err
	}
	return j.encoded(snap, v.Detail), nil
}

func (j *judging) snapshotFor(v StatusQuery, was statusSnapshot) (statusSnapshot, error) {
	now := time.Now()
	part := &runstatus.Snapshot{}
	if v.Head == "" {
		whole := j.kept(v.Own)
		if v.Detail != runstatus.DetailMinimum {
			return whole, nil
		}
		part.Status = whole.snap.Status
	} else {
		snap, err := j.live.snapshot(now, v)
		if err != nil {
			return statusSnapshot{}, err
		}
		part.Status = snap.Status
	}
	if v.Detail == runstatus.DetailMinimum {
		part.Nodes = part.Nodes[:1]
	}
	return was.next(part), nil
}

func (j *judging) kept(own bool) statusSnapshot {
	if !own {
		return j.status.last()
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.own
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
	var sent statusSnapshot
	return j.whenJudged(ctx, func() error {
		is, err := j.snapshotFor(v, sent)
		if err != nil {
			return nil
		}
		sent = is
		return each(j.encoded(is, v.Detail))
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
