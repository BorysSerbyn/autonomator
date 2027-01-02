package runstatus

import (
	"slices"
	"time"
)

type Snapshot struct {
	Status
	UpdatedAt   time.Time
	Held        map[string]bool
	StillToRead map[string]bool
	Silent      map[string]bool
	Rows        []Entry
}

func (s *Snapshot) WhatSpeaks() []Node {
	silent := func(key string) bool { return s.Silent[key] }
	speaks := []Node{s.Nodes[0]}
	for _, n := range s.Nodes[1:] {
		if !silent(n.Key) {
			speaks = append(speaks, n)
		}
	}
	for i, n := range speaks {
		speaks[i].Below = slices.DeleteFunc(slices.Clone(n.Below), silent)
	}
	return speaks
}

func (s *Snapshot) Row(name string) Entry {
	if s != nil {
		if i := slices.IndexFunc(s.Rows, func(e Entry) bool { return e.Name == name }); i >= 0 {
			return s.Rows[i]
		}
	}
	return Entry{}
}

func (s *Status) Head() Node {
	if s == nil || len(s.Nodes) == 0 {
		return Node{}
	}
	return s.Nodes[0]
}

func (s *Status) Reaching() []Reason {
	h := s.Head()
	return slices.Concat(h.Problems, h.ProblemsBelow)
}
