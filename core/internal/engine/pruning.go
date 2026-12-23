package engine

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/dispatch"
	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

func pruneHistory(_ context.Context, a *App, _ dispatch.Due) ([]Mutation, error) {
	var pruned []Mutation
	now := time.Now()
	aged, listed := a.graph.agedNotices(a.notificationRetention(), now)
	if len(aged) > 0 {
		pruned = append(pruned, &notificationsDropped{IDs: aged})
	}
	vals := a.Settings()
	hooks, err := history.Hooks(a.Layout.History())
	drops := map[string][]string{}
	for _, hook := range hooks {
		runs, opened := a.runsOf(hook)
		ids, read := history.Pruned(runs, history.Retention{Before: now.AddDate(0, 0, -vals.Int("history.retention-days")), Most: vals.Int("history.max-runs"), CatchUpFrom: a.catchUpFrom(hook, now)})
		if len(ids) > 0 {
			drops[hook] = ids
		}
		err = errors.Join(err, opened, read)
	}
	if len(drops) > 0 {
		pruned = append(pruned, &runsDropped{Drops: drops})
	}
	for _, n := range installed[*automation](a.graph) {
		stale, listed := n.staleGaps(now)
		if len(stale) > 0 {
			pruned = append(pruned, &gapsDropped{Name: n.name, IDs: stale})
		}
		err = errors.Join(err, listed)
	}
	if gone := a.graph.goneSince(now.AddDate(0, 0, -vals.Int("history.retention-days"))); len(gone) > 0 {
		pruned = append(pruned, &goneForgotten{gone})
	}
	logs := a.graph.streamLogs()
	for _, name := range slices.Sorted(maps.Keys(logs)) {
		stale, listed := logs[name].Stale(now)
		if len(stale) > 0 {
			pruned = append(pruned, &streamEventsDropped{Stream: name, IDs: stale})
		}
		err = errors.Join(err, listed)
	}
	spent, spentListed := a.graph.backend().spends().Listed()
	var old []string
	for _, s := range spent {
		if now.Sub(s.At) > usage.Week {
			old = append(old, s.ID)
		}
	}
	if len(old) > 0 {
		pruned = append(pruned, &spendDropped{IDs: old})
	}
	return pruned, errors.Join(err, listed, spentListed)
}

func (a *App) catchUpFrom(hook string, now time.Time) time.Time {
	def, err := a.readAutomation(hook)
	if err != nil || def.BadSetting != nil || def.Config.gapWindow() == 0 {
		return time.Time{}
	}
	return now.Add(-def.Config.gapWindow())
}

type goneForgotten struct{ Installed []*Installed }

func (g *graph) goneSince(before time.Time) (gone []*Installed) {
	for _, o := range allKept[UserDefined](g) {
		if in := o.installed(); in.goneBefore(before) && o.(saver).saved() != nil {
			gone = append(gone, in)
		}
	}
	return gone
}

func (c *goneForgotten) apply(g *graph) (effect, error) {
	did := bookkeeping()
	var errs []error
	var names []string
	for _, in := range c.Installed {
		if in.fileGone.Load() == nil {
			continue
		}
		forgot, err := g.forget(in.store, in.name)
		did, errs, names = did.and(forgot), append(errs, err), append(names, in.name)
	}
	took, err := g.takeIn(takenIn{Names: names})
	return did.and(took), errors.Join(append(errs, err)...)
}

type spendDropped struct{ IDs []string }

func (c *spendDropped) apply(g *graph) (effect, error) {
	return changed(), g.backend().spends().Drop(c.IDs...)
}

type runsDropped struct{ Drops map[string][]string }

func (c *runsDropped) apply(g *graph) (effect, error) {
	did := changed()
	var errs []error
	for hook, ids := range c.Drops {
		runs, err := g.app.runsOf(hook)
		errs = append(errs, err, runs.Drop(ids...))
		at, ticked := g.clock().ticked().UpTo(hook)
		if n := g.automation(hook); n != nil && ticked && n.listenedUpTo(at) {
			did.nodes = append(did.nodes, n)
		}
	}
	return did, errors.Join(errs...)
}
