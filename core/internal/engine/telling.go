package engine

import "github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"

type Notification struct{ reporters.Notice }

type news struct {
	notices []reporters.Notice
	lines   []string
	noting  Mutation
}

func (g *graph) tell(n news) error {
	for _, line := range n.lines {
		logf("%s", line)
	}
	ms := make([]Mutation, len(n.notices))
	for i, notice := range n.notices {
		ms[i] = Notification{notice}
	}
	return g.writer.apply(append(ms, n.noting)...)
}
