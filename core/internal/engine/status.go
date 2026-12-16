package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (g *graph) judge(was *runstatus.Status, now, validUntil time.Time) (*runstatus.Status, error) {
	a := g.current()
	s, top, err := g.status(now)
	if err != nil {
		return nil, err
	}
	s = runstatus.Next(was, s, now, validUntil)
	return s, a.noteChanges(top, s, now)
}

func (g *graph) status(now time.Time) (*runstatus.Status, *appNode, error) {
	a := g.current()
	facts, err := a.RunFacts()
	if err != nil {
		return nil, nil, err
	}
	waiting := waitingIn(g.top().notesOf(""))
	top, entries, err := a.judgement(g, facts, waiting, now)
	if err != nil {
		return nil, nil, err
	}
	s := statusSaying(problemsBelow(top))
	s.Entries, s.Remotes, s.PendingAcknowledgements = entries, g.remoteStates(), len(waiting)
	s.Waiting = waiting[:min(len(waiting), runstatus.WaitingShown)]
	return s, top, nil
}

func statusSaying(problems []problem.Problem) *runstatus.Status {
	s := &runstatus.Status{Reasons: []runstatus.Reason{}}
	for _, p := range problems {
		target := p.Target()
		s.Reasons = append(s.Reasons, runstatus.Reason{Target: target, Text: p.What.String(), Detail: p.Fix.String(),
			Health: runstatus.Health(p.Severity), Failed: target.Run != "" && !target.Gaps, Setup: p.Setup})
		if p.Setup {
			s.Setup++
		}
	}
	return s
}

func waitingIn(f *notifications.File) []runstatus.Waiting {
	out := []runstatus.Waiting{}
	for _, n := range f.Waiting() {
		out = append(out, runstatus.Waiting{ID: n.ID, Title: n.Title})
	}
	return out
}
