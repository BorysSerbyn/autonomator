package runstatus

import "slices"

type Snapshot struct {
	Status
	Held    map[string]bool `json:"held,omitempty"`
	Untold  map[string]bool `json:"untold,omitempty"`
	Rows    []Entry         `json:"rows,omitempty"`
	Updated *Updated        `json:"updated,omitempty"`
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
