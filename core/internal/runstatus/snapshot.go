package runstatus

import (
	"slices"
	"time"
)

type Snapshot struct {
	At      time.Time `json:"at"`
	Nodes   []Node    `json:"nodes"`
	Rows    []Entry   `json:"rows,omitempty"`
	Updated *Updated  `json:"updated,omitempty"`
}

func SnapshotOf(all *Status) *Snapshot {
	if all == nil {
		return nil
	}
	return &Snapshot{At: all.UpdatedAt, Nodes: all.Nodes, Rows: all.Entries, Updated: all.Updated}
}

func (s *Snapshot) Head() Node {
	if s == nil || len(s.Nodes) == 0 {
		return Node{}
	}
	return s.Nodes[0]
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
