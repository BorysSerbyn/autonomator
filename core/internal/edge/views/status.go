package views

import (
	"slices"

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
	return StatusesAt(detail, h)(s)
}

func StatusesAt(detail runstatus.Detail, h Hiding) func(*runstatus.Status) *runstatus.Status {
	var last lastLayout
	return func(s *runstatus.Status) *runstatus.Status { return statusAt(s, detail, h, &last) }
}

func statusAt(s *runstatus.Status, detail runstatus.Detail, h Hiding, last *lastLayout) *runstatus.Status {
	if s == nil {
		return nil
	}
	worded := *s
	worded.Nodes = slices.Clone(s.Nodes)
	for i := range worded.Nodes {
		n := &worded.Nodes[i]
		n.Summary, n.Says = nodeSummary(*n), said.Text{}
		if detail == runstatus.DetailMinimum || detail == runstatus.DetailTree {
			n.Problems, n.ProblemsBelow, n.UserDefined = nil, nil, false
		}
		if detail == runstatus.DetailMinimum {
			n.Below = nil
		}
	}
	switch detail {
	case runstatus.DetailGraph:
		draw(&worded, h, last)
	case runstatus.DetailLoops:
		drawLoops(&worded, h)
	}
	if detail != runstatus.DetailAll {
		for i := range worded.Nodes {
			worded.Nodes[i].TendedBy, worded.Nodes[i].JudgesItself = nil, false
		}
	}
	return &worded
}
