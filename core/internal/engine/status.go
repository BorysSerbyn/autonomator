package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

func (a *App) RunStatus() (*runstatus.Status, error) { return runstatus.Load(a.Layout.RunStatus()) }

func (a *App) RunFacts() (*runstatus.Facts, error) { return runstatus.LoadFacts(a.Layout.RunFacts()) }

func (a *App) WriteStatus(now time.Time) error {
	return runstatus.Write(a.Layout.RunStatus(), now, func(was *runstatus.Status) (*runstatus.Status, error) {
		return a.status(was.SchedulerAlive(now), now)
	})
}

func (a *App) status(alive bool, now time.Time) (*runstatus.Status, error) {
	facts, err := a.RunFacts()
	if err != nil {
		return nil, err
	}
	waiting, err := a.waiting()
	if err != nil {
		return nil, err
	}
	t, err := a.Tree(Facts{Facts: facts, Alive: alive, Waiting: waiting}, now)
	if err != nil {
		return nil, err
	}
	s := &runstatus.Status{Entries: t.entries, Remotes: facts.Remotes, PendingAcknowledgements: len(waiting),
		Waiting: waiting[:min(len(waiting), runstatus.WaitingShown)], Reasons: []runstatus.Reason{}}
	for _, p := range t.App.All() {
		target := appTarget(p)
		s.Reasons = append(s.Reasons, runstatus.Reason{Target: target, Text: p.What.String(), Detail: p.Fix.String(),
			Health: runstatus.Health(p.Severity), Failed: target.Run != "" && !target.Gaps, Setup: p.Setup})
		if p.Setup {
			s.Setup++
		}
	}
	return s, nil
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
