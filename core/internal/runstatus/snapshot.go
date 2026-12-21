package runstatus

import (
	"slices"
	"time"
)

type Snapshot struct {
	At      time.Time `json:"at"`
	Nodes   []Judged  `json:"nodes"`
	Rows    []Entry   `json:"rows,omitempty"`
	Updated *Updated  `json:"updated,omitempty"`
}

type Judged struct {
	Node
	Held     bool `json:"held,omitempty"`
	Notifies bool `json:"notifies,omitempty"`
}

func (s *Snapshot) Head() Judged {
	if s == nil || len(s.Nodes) == 0 {
		return Judged{}
	}
	return s.Nodes[0]
}

func (s *Snapshot) Status(d Detail) *Status {
	if s == nil {
		return nil
	}
	st := &Status{SchemaVersion: SchemaVersion, UpdatedAt: s.At, Nodes: []Node{}}
	for _, n := range s.Nodes {
		st.Nodes = append(st.Nodes, n.Node)
		if d == DetailMinimum {
			break
		}
	}
	return st
}

func (s *Snapshot) Reaching() []Reason {
	h := s.Head()
	return slices.Concat(h.Problems, h.ProblemsBelow)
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
