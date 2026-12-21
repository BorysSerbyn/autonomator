package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
)

var shownWords = map[string]runstatus.Shown{
	edge.ClockNouns: {Section: edge.ClockNouns, SectionTitle: edge.ClockTitle, Noun: edge.ClockNoun, Icon: edge.IconClock},
	edge.EventNouns: {Section: edge.EventNouns, SectionTitle: edge.EventTitle, Noun: edge.EventNoun, Icon: edge.IconBolt},
}

func Shown(s *runstatus.Shown) {
	if w, ok := shownWords[s.Section]; ok {
		*s = w
	}
}

func Entry(e *runstatus.Entry) {
	Shown(&e.Shown)
	entryWords(e)
}

func StatusAt(s *runstatus.Status, detail runstatus.Detail, h Hiding) *runstatus.Status {
	if s == nil {
		return nil
	}
	for i := range s.Nodes {
		n := &s.Nodes[i]
		n.Summary, n.Says = treeNodeSummary(*n), said.Text{}
		if detail == runstatus.DetailMinimum || detail == runstatus.DetailTree {
			n.Problems, n.ProblemsBelow, n.UserDefined = nil, nil, false
		}
		if detail == runstatus.DetailMinimum {
			n.Below = nil
		}
	}
	if detail == runstatus.DetailGraph {
		draw(s, h)
	}
	return s
}
