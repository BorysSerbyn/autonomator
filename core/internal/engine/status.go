package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"time"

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
		v.Detail = runstatus.DetailProblems
	}
	return v
}

func (v StatusQuery) kept() bool {
	d := v.normal().Detail
	return v.Head == "" && (d == runstatus.DetailProblems || d == runstatus.DetailAll)
}

type topNode struct {
	*appNode
	below []statustree.Node
}

func (n *topNode) Below() []statustree.Node { return n.below }

func (g *graph) tops() (whole, own *topNode) {
	app := g.top()
	own = &topNode{appNode: app}
	for _, n := range installed[*automation](g) {
		if n.def() != nil {
			own.below = append(own.below, n)
		}
	}
	for _, n := range installed[underTheHead](g) {
		own.below = append(own.below, n)
	}
	for _, n := range allKept[*appStream](g) {
		own.below = append(own.below, n)
	}
	for _, e := range g.closedApps() {
		own.below = append(own.below, e)
	}
	whole = &topNode{appNode: app, below: slices.Clone(own.below)}
	for _, n := range installed[*remoteNode](g) {
		whole.below = append(whole.below, n)
	}
	return whole, own
}

func (g *graph) status(now time.Time, v StatusQuery) (*runstatus.Status, error) {
	ss, err := g.statuses(now, v)
	if err != nil {
		return nil, err
	}
	return ss[0], nil
}

func (g *graph) statuses(now time.Time, qs ...StatusQuery) (out []*runstatus.Status, err error) {
	err = g.loop.judged(func(whole, own *topNode) error {
		t := statustree.NewTree(now)
		gathering := len(installed[*Sensor](g)) > 0 && !g.sensed.Load()
		for _, q := range qs {
			top := whole
			if q.Own {
				top = own
			}
			head := statustree.Find(top, q.Head)
			if head == nil {
				return fmt.Errorf("nothing called %s is in the status", q.Head)
			}
			s := t.Status(head, q.Detail)
			for i := range s.Nodes {
				s.Nodes[i].Held = s.Nodes[i].Held || gathering
			}
			out = append(out, s)
		}
		return nil
	})
	return out, err
}

func changes(each func(*runstatus.Status) error) func(*runstatus.Status) error {
	var last []byte
	return func(s *runstatus.Status) error {
		b, err := json.Marshal(s)
		if err != nil || bytes.Equal(b, last) {
			return err
		}
		last = b
		return each(s)
	}
}

func (l *loop) judged(use func(whole, own *topNode) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.g.app; a != nil {
		defer a.startWalk()()
	}
	return use(l.g.tops())
}
