package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type StatusQuery struct {
	Head   string           `json:"head,omitempty"`
	Detail runstatus.Detail `json:"detail,omitempty"`
	Check  bool             `json:"check,omitempty"`
	Own    bool             `json:"own,omitempty"`
}

func (v StatusQuery) normal() StatusQuery {
	if v.Detail == "" {
		v.Detail = runstatus.DetailTree
	}
	return v
}

type topOfTheStatus struct {
	whole   *evaluating.Output[*wholeStatus]
	watched *evaluating.Output[watched]
}

type wholeStatus struct {
	all, own drawable
	grey     bool
}

type drawable struct {
	*statustree.Status
	drawn func() *drawnStatus
}

type drawnStatus struct {
	*runstatus.Snapshot
	nodes func() []byte
}

func whole(all, own *statustree.Status, grey bool) *wholeStatus {
	drawnOnce := func(s *statustree.Status) drawable {
		return drawable{s, sync.OnceValue(func() *drawnStatus { return drawn(s, grey) })}
	}
	return &wholeStatus{drawnOnce(all), drawnOnce(own), grey}
}

func (w *wholeStatus) Health() runstatus.Health {
	if w == nil || w.grey {
		return runstatus.HealthNone
	}
	return w.all.Health()
}

func (w *wholeStatus) Same(as *wholeStatus) bool {
	return w == as || w.grey == as.grey && w.all.Same(as.all.Status)
}

func drawn(s *statustree.Status, grey bool) *drawnStatus {
	d := &drawnStatus{Snapshot: s.Snapshot(grey)}
	d.nodes = sync.OnceValue(func() []byte {
		nodes, _ := json.Marshal(d.Nodes)
		return nodes
	})
	return d
}

func (d *drawnStatus) at(when time.Time) *runstatus.Snapshot {
	is := *d.Snapshot
	is.UpdatedAt = when
	return &is
}

type StatusFacts struct {
	runstatus.Status
	forTheDrawings
}

type forTheDrawings struct {
	DevMode    *bool            `json:"devMode,omitempty"`
	Evaluators *EvaluatorsFacts `json:"evaluators,omitempty"`
}

type encodedStatus struct {
	runstatus.Status
	forTheDrawings
	Nodes json.RawMessage `json:"nodes"`
}

func (w watched) partFor(v StatusQuery) (*encodedStatus, error) {
	top := w.whole.all
	if v.Own {
		top = w.whole.own
	}
	is := top.drawn
	if v.Head != "" {
		head := statustree.Find(top.Status, v.Head)
		if head == nil {
			return nil, fmt.Errorf("nothing called %s is in the status", v.Head)
		}
		is = func() *drawnStatus { return drawn(head, w.whole.grey) }
	}
	d := is()
	s := &encodedStatus{Status: d.Status, forTheDrawings: forTheDrawings{DevMode: &w.devMode}}
	if v.Detail == runstatus.DetailMinimum {
		s.Nodes, _ = json.Marshal(d.Nodes[:1])
	} else {
		s.Nodes = d.nodes()
	}
	if !v.Detail.Drawn() {
		s.ValidUntil = &w.until
	}
	return s, nil
}

type watched struct {
	whole   *wholeStatus
	until   time.Time
	devMode bool
}

func (w watched) Health() runstatus.Health { return w.whole.Health() }

func (w watched) Same(as watched) bool {
	return w.whole == as.whole && w.until.Equal(as.until) && w.devMode == as.devMode
}

type watchers struct {
	mu   sync.Mutex
	last *pushedStatus
	next chan struct{}
}

type pushedStatus struct {
	watched
	at time.Time
}

func (w *watchers) shows(is watched, at time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last != nil && w.last.whole == is.whole {
		at = w.last.at
	}
	w.last = &pushedStatus{is, at}
	close(w.next)
	w.next = make(chan struct{})
}

func (w *watchers) shown() (is *pushedStatus, next <-chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last, w.next
}

func (w *watchers) follow(ctx context.Context, v StatusQuery, send func(*encodedStatus) error) error {
	for {
		is, next := w.shown()
		if is != nil {
			if part, err := is.partFor(v); err == nil {
				if err := send(part); err != nil {
					return err
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-next:
		}
	}
}
