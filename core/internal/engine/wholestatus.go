package engine

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/evaluating"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/statustree"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type StatusQuery struct {
	Head   string           `json:"head,omitempty"`
	Detail runstatus.Detail `json:"detail,omitempty"`
	Check  bool             `json:"check,omitempty"`
	Own    bool             `json:"own,omitempty"`
	Follow bool             `json:"follow,omitempty"`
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
	nodes, thatSpeak, followed func() []byte
}

func whole(all, own *statustree.Status, grey bool) *wholeStatus {
	drawnOnce := func(s *statustree.Status) drawable {
		return drawable{s, sync.OnceValue(func() *drawnStatus { return drawn(s, grey) })}
	}
	is := &wholeStatus{all: drawnOnce(all), grey: grey}
	if is.own = is.all; own != all {
		is.own = drawnOnce(own)
	}
	return is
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
	d.nodes = encodedOnce(func() []runstatus.Node { return d.Nodes })
	d.thatSpeak = encodedOnce(d.WhatSpeaks)
	d.followed = encodedOnce(func() []runstatus.Node { return withoutTheirHooks(d.WhatSpeaks()) })
	return d
}

func withoutTheirHooks(nodes []runstatus.Node) []runstatus.Node {
	nodes = slices.Clone(nodes)
	for i := range nodes {
		nodes[i].TendedBy, nodes[i].JudgesItself = nil, false
	}
	return nodes
}

func encodedOnce(nodes func() []runstatus.Node) func() []byte {
	return sync.OnceValue(func() []byte {
		encoded, _ := json.Marshal(nodes())
		return encoded
	})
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
	DevMode *bool `json:"devMode,omitempty"`
	drawnFrom
}

type drawnFrom struct {
	Evaluators  *EvaluatorsFacts  `json:"evaluators,omitempty"`
	Automations *AutomationsFacts `json:"automations,omitempty"`
}

type encodedStatus struct {
	runstatus.Status
	forTheDrawings
	Nodes json.RawMessage `json:"nodes"`
	until time.Time
}

func (w *pushedStatus) partFor(v StatusQuery) (*encodedStatus, error) {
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
	devMode, until := w.devMode, w.until
	s := &encodedStatus{Status: runstatus.Status{SchemaVersion: d.SchemaVersion, Pages: w.pages}, forTheDrawings: forTheDrawings{&devMode, w.drawnFrom}, until: until}
	switch {
	case v.Detail == runstatus.DetailMainLoop:
		s.Nodes = json.RawMessage("[]")
	case v.Detail == runstatus.DetailMinimum, v.Detail == runstatus.DetailAutomations:
		s.Nodes, _ = json.Marshal(d.Nodes[:1])
	case v.Detail.ShowsHowItWorks():
		s.Nodes = d.nodes()
	case v.Follow:
		s.Nodes = d.followed()
	default:
		s.Nodes = d.thatSpeak()
	}
	if !v.Detail.Drawn() {
		s.ValidUntil = &until
	}
	return s, nil
}

type watched struct {
	whole   *wholeStatus
	until   time.Time
	devMode bool
	pages   []product.Page
}

func (w watched) Health() runstatus.Health { return w.whole.Health() }

func (w watched) Same(as watched) bool {
	return w.whole == as.whole && w.until.Equal(as.until) && w.devMode == as.devMode &&
		(w.pages == nil) == (as.pages == nil) && slices.EqualFunc(w.pages, as.pages, func(p, q product.Page) bool { return p.ID == q.ID })
}

type pushedStatus struct {
	watched
	at time.Time
	drawnFrom
}
