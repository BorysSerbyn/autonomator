package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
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

func Status(s *runstatus.Status) *runstatus.Status {
	if s == nil {
		return nil
	}
	for i := range s.Entries {
		Entry(&s.Entries[i])
	}
	for i := range s.Remotes {
		Remote(&s.Remotes[i])
	}
	s.Summary = statusSummary(s)
	return s
}

func StatusAt(s *runstatus.Status, detail runstatus.Detail, h Hiding) *runstatus.Status {
	s = Status(s)
	if s == nil {
		return nil
	}
	for i := range s.Nodes {
		n := &s.Nodes[i]
		n.Summary = treeNodeSummary(*n)
		if detail == runstatus.DetailMinimum || detail == runstatus.DetailTree {
			n.Problems, n.ProblemsBelow, n.Unmet, n.Held, n.Notifies, n.UserDefined = nil, nil, nil, false, false, false
		}
		if detail == runstatus.DetailMinimum {
			n.Below = nil
		}
	}
	switch detail {
	case runstatus.DetailMinimum, runstatus.DetailTree:
		s.Reasons, s.Summary = nil, ""
	case runstatus.DetailLine:
		s.Reasons = nil
	case runstatus.DetailGraph:
		draw(s, h)
	}
	return s
}
