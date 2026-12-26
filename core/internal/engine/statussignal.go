package engine

import (
	"bytes"
	"encoding/json"

	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

const theStatus = signalOf[statusAnswer]("watch the status")

type statusAnswer struct {
	snap        *runstatus.Snapshot
	nodes, rest []byte
}

func (a statusAnswer) next(s *runstatus.Snapshot) statusAnswer {
	is := statusAnswer{snap: s}
	is.nodes, _ = json.Marshal(s.Nodes)
	is.rest, _ = json.Marshal([]any{s.Held, s.Rows})
	if a.snap != nil && bytes.Equal(is.nodes, a.nodes) {
		s.UpdatedAt = a.snap.UpdatedAt
	}
	if is.same(a) {
		return a
	}
	return is
}

func (a statusAnswer) same(as statusAnswer) bool {
	return as.snap != nil && bytes.Equal(a.nodes, as.nodes) && bytes.Equal(a.rest, as.rest)
}
