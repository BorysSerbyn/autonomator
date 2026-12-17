package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/problem"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (g *graph) judge(was *runstatus.Status, now, validUntil time.Time) (s *runstatus.Status, err error) {
	err = g.judged(now, func(judged *runstatus.Status, top *appNode) error {
		s = runstatus.Next(was, judged, now, validUntil)
		return g.current().noteChanges(top, s, now)
	})
	return s, err
}

func (g *graph) status(now time.Time) (s *runstatus.Status, err error) {
	err = g.judged(now, func(judged *runstatus.Status, _ *appNode) error {
		s = judged
		return nil
	})
	return s, err
}

func (g *graph) judged(now time.Time, use func(*runstatus.Status, *appNode) error) error {
	g.judging.Lock()
	defer g.judging.Unlock()
	s, top, err := g.statusOf(now)
	if err != nil {
		return err
	}
	return use(s, top)
}

func (g *graph) statusOf(now time.Time) (*runstatus.Status, *appNode, error) {
	a := g.current()
	facts, err := a.RunFacts()
	if err != nil {
		return nil, nil, err
	}
	waiting := waitingIn(g.top().own())
	top, entries, err := a.judgement(g, facts, waiting, now)
	if err != nil {
		return nil, nil, err
	}
	s := statusSaying(top.problems())
	s.PendingAcknowledgements = len(waiting)
	s.Entries = entries
	for _, n := range g.remoteNodes() {
		f := n.followed()
		s.Remotes = append(s.Remotes, f.Remote)
		if f.Status != nil {
			for _, e := range f.Status.Entries {
				s.Entries = append(s.Entries, e.OnRemote(f.Name, f.State == runstatus.RemoteConnected))
			}
		}
	}
	s.Waiting = waiting[:min(len(waiting), runstatus.WaitingShown)]
	return s, top, nil
}

func (top *appNode) problems() []problem.Problem {
	out := problemsBelow(top)
	for _, n := range top.paused {
		if n.neverStarted() {
			for _, p := range n.Problems() {
				if p.Setup {
					p.On = n
					out = append(out, p)
				}
			}
		}
	}
	return out
}

func statusSaying(problems []problem.Problem) *runstatus.Status {
	s := &runstatus.Status{Reasons: []runstatus.Reason{}, Open: runstatus.Target{Action: "show-app"}}
	for _, p := range problems {
		target := p.Target()
		s.Reasons = append(s.Reasons, runstatus.Reason{Target: target, Text: p.What.String(), Detail: p.Fix.String(),
			Health: runstatus.Health(p.Severity), Failed: target.Run != "" && !target.Gaps, Setup: p.Setup})
		if p.Setup {
			s.Setup, s.Open.Action = s.Setup+1, "show-setup"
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
