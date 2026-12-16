package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (a *App) WriteStatus(now time.Time) error {
	if a.schedulerAlive(now) {
		return nil
	}
	return a.writeStatus(newGraph(), now)
}

func (a *App) schedulerAlive(now time.Time) bool {
	s, err := a.RunStatus()
	return err == nil && s != nil && s.SchedulerAlive(now)
}

func (a *App) writeStatus(g *graph, now time.Time) error {
	return runstatus.Write(a.Layout.RunStatus(), now, func(was *runstatus.Status) (*runstatus.Status, error) {
		s, top, err := a.status(g.reload(a), was.SchedulerAlive(now), now)
		if err == nil {
			err = a.noteChanges(top, s, now)
		}
		return s, err
	})
}

func (a *App) status(g *graph, alive bool, now time.Time) (*runstatus.Status, *appNode, error) {
	facts, err := a.RunFacts()
	if err != nil {
		return nil, nil, err
	}
	waiting, err := a.waiting()
	if err != nil {
		return nil, nil, err
	}
	top, entries, err := a.judgement(g, facts, alive, waiting, now)
	if err != nil {
		return nil, nil, err
	}
	s := &runstatus.Status{Entries: entries, Remotes: facts.Remotes, PendingAcknowledgements: len(waiting),
		Waiting: waiting[:min(len(waiting), runstatus.WaitingShown)], Reasons: []runstatus.Reason{}}
	for _, p := range problemsBelow(top) {
		target := p.Target()
		s.Reasons = append(s.Reasons, runstatus.Reason{Target: target, Text: p.What.String(), Detail: p.Fix.String(),
			Health: runstatus.Health(p.Severity), Failed: target.Run != "" && !target.Gaps, Setup: p.Setup})
		if p.Setup {
			s.Setup++
		}
	}
	return s, top, nil
}

func (a *App) waiting() ([]runstatus.Waiting, error) {
	f, err := notifications.Load(a.Layout.Notifications())
	if err != nil {
		return nil, err
	}
	out := []runstatus.Waiting{}
	for _, n := range f.Waiting() {
		out = append(out, runstatus.Waiting{ID: n.ID, Title: n.Title})
	}
	return out, nil
}
