package views

import (
	"slices"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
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

func StatusAt(s *engine.StatusFacts, detail runstatus.Detail, h HowDrawn) *runstatus.Status {
	return StatusesAt(detail, h)(s)
}

func StatusesAt(detail runstatus.Detail, h HowDrawn) func(*engine.StatusFacts) *runstatus.Status {
	var last lastLayout
	return func(s *engine.StatusFacts) *runstatus.Status {
		if s == nil {
			return nil
		}
		if h.InRoom() {
			return Following(s)(h.Followed)
		}
		worded := s.Status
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
			draw(&worded, h, &last)
		case runstatus.DetailLoops:
			drawLoops(&worded, h)
		case runstatus.DetailEvaluators:
			drawEvaluators(&worded, s.Evaluators, h)
		}
		if worded.Graph != nil {
			worded.Graph.Views = viewsWith(s.DevMode)
		}
		if detail != runstatus.DetailAll {
			for i := range worded.Nodes {
				worded.Nodes[i].TendedBy, worded.Nodes[i].JudgesItself = nil, false
			}
		}
		return &worded
	}
}
