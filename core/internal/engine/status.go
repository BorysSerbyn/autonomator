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
	return v.Head == "" && v.normal().Detail == runstatus.DetailProblems
}

type topNode struct {
	*appNode
	below   []statustree.Node
	waiting int
}

func (n *topNode) Below() []statustree.Node { return n.below }

func (n *topNode) Shows(*statustree.Tree) runstatus.Status {
	return runstatus.Status{PendingAcknowledgements: n.waiting}
}

func (g *graph) judged(use func(whole, own *topNode) error) error {
	g.judging.Lock()
	defer g.judging.Unlock()
	return use(g.tops())
}

func (g *graph) tops() (whole, own *topNode) {
	app := g.top()
	own = &topNode{appNode: app, waiting: len(app.read().Waiting())}
	for _, n := range installed[*automation](g) {
		if n.def.Load() != nil {
			own.below = append(own.below, n)
		}
	}
	own.below = append(own.below, g.ownNodes()...)
	for _, e := range g.closedApps() {
		own.below = append(own.below, e)
	}
	whole = &topNode{appNode: app, below: slices.Clone(own.below), waiting: own.waiting}
	for _, n := range installed[*remoteNode](g) {
		whole.below = append(whole.below, n)
	}
	return whole, own
}

func (g *graph) ownNodes() []statustree.Node {
	var out []statustree.Node
	for _, n := range g.top().gatherers {
		out = append(out, n)
	}
	for _, n := range installed[*statusReactor](g) {
		out = append(out, n)
	}
	return append(out, g.appUpdate(), g.mcpConnection(), g.runHistory())
}

func (g *graph) status(now time.Time, v StatusQuery) (*runstatus.Status, error) {
	ss, err := g.statuses(now, v)
	if err != nil {
		return nil, err
	}
	return ss[0], nil
}

func (g *graph) statuses(now time.Time, qs ...StatusQuery) (out []*runstatus.Status, err error) {
	err = g.judged(func(whole, own *topNode) error {
		t := statustree.NewTree(now)
		gathering := slices.ContainsFunc(whole.gatherers, (*gatherer).unread)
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
