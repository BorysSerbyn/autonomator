package engine

import (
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
		v.Detail = runstatus.DetailTree
	}
	return v
}

type topNode struct {
	*appNode
	below []statustree.Node
}

func (n *topNode) Below() []statustree.Node { return n.below }

func (g *graph) tops() (whole, own *topNode) {
	app := g.theApp()
	own = &topNode{appNode: app}
	for _, n := range installed[rightBelowTheApp](g) {
		if n.belowTheApp() {
			own.below = append(own.below, n)
		}
	}
	for _, n := range installed[*automation](g) {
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

func (g *graph) snapshot(now time.Time, v StatusQuery) (*runstatus.Snapshot, error) {
	ss, err := g.snapshots(now, v)
	if err != nil {
		return nil, err
	}
	return ss[0], nil
}

func (g *graph) snapshots(now time.Time, qs ...StatusQuery) (out []*runstatus.Snapshot, err error) {
	err = g.writer.withTops(func(whole, own *topNode) error {
		t := statustree.NewTree(now)
		gathering := g.gathering.Load()
		for _, q := range qs {
			top := whole
			if q.Own {
				top = own
			}
			head := statustree.Find(top, q.Head)
			if head == nil {
				return fmt.Errorf("nothing called %s is in the status", q.Head)
			}
			s := t.Snapshot(head, gathering)
			s.UpdatedAt = now
			out = append(out, s)
		}
		return nil
	})
	return out, err
}

func changes(each func(*runstatus.Status)) func(*runstatus.Status) {
	var last *runstatus.Status
	until := func(s *runstatus.Status) time.Time {
		if s.ValidUntil == nil {
			return time.Time{}
		}
		return *s.ValidUntil
	}
	return func(s *runstatus.Status) {
		if last != nil && s.UpdatedAt.Equal(last.UpdatedAt) && until(s).Equal(until(last)) {
			return
		}
		last = s
		each(s)
	}
}

func (w *writer) withTops(use func(whole, own *topNode) error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return use(w.g.tops())
}
