package engine

import (
	"bytes"
	"encoding/json"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const theStatus = snapshotsOf[statusSnapshot]("watch the status")

type statusSnapshot struct {
	snap        *runstatus.Snapshot
	nodes, rest []byte
}

func (a statusSnapshot) next(s *runstatus.Snapshot) statusSnapshot {
	is := statusSnapshot{snap: s}
	is.nodes, _ = json.Marshal(s.Nodes)
	is.rest, _ = json.Marshal([]any{s.Held, s.Rows})
	if a.snap != nil && bytes.Equal(is.nodes, a.nodes) {
		s.UpdatedAt = a.snap.UpdatedAt
	}
	return is
}

func (a statusSnapshot) same(as statusSnapshot) bool {
	return as.snap != nil && bytes.Equal(a.nodes, as.nodes) && bytes.Equal(a.rest, as.rest)
}
