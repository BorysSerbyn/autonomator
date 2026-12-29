package engine

import (
	"context"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/passing"
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
)

type Notification struct{ reporters.Notice }

type news struct {
	notices []reporters.Notice
	lines   []string
	noting  Mutation
	because []*passing.Change
}

func (g *graph) tell(n news) error {
	for _, line := range n.lines {
		logf("%s", line)
	}
	var ms []Mutation
	for _, notice := range n.notices {
		logf("notifying: %s", notice.Says())
		ms = append(ms, Notification{notice})
	}
	if n.noting != nil {
		ms = append(ms, n.noting)
	}
	if len(ms) > 0 {
		if err := g.writer.applyFor(passing.Because(context.Background(), n.because), ms...); err != nil {
			return err
		}
	}
	for _, notice := range n.notices {
		logf("notified: %s", notice.Says())
	}
	return nil
}
