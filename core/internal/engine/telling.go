package engine

import "github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"

type Notification struct{ reporters.Notice }

type news struct {
	notices []reporters.Notice
	lines   []string
	noting  Mutation
	settled string
}

func (g *graph) tell(n news) error {
	for _, line := range n.lines {
		logf("%s", line)
	}
	var ms []Mutation
	for _, notice := range n.notices {
		ms = append(ms, Notification{notice})
	}
	if n.noting != nil {
		ms = append(ms, n.noting)
	}
	if len(ms) > 0 {
		if err := g.writer.apply(ms...); err != nil {
			return err
		}
	}
	if n.settled != "" {
		logf("%s", n.settled)
	}
	return nil
}
