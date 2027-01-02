package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/history"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
)

type formerListening struct {
	Schedule occurrence.Schedule `json:"schedule"`
	Since    time.Time           `json:"since"`
	Off      []formerSpan        `json:"off,omitempty"`
}

type formerSpan struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to,omitzero"`
}

func (l formerListening) off(t time.Time) bool {
	return slices.ContainsFunc(l.Off, func(s formerSpan) bool { return !t.Before(s.From) && (s.To.IsZero() || t.Before(s.To)) })
}

type formerClock struct {
	Ticked *time.Time                 `json:"ticked"`
	On     map[string]formerListening `json:"on"`
}

type formerGapMarks struct {
	Dismissed  map[string]time.Time `json:"dismissed,omitempty"`
	Backfilled []time.Time          `json:"backfilled,omitempty"`
}

func gapsAndSpendFromHistory(a *App, _ secrets.Store) error {
	clockFile := a.Layout.in("scheduler-state.json")
	if runs, _ := os.ReadDir(a.Layout.History()); len(runs) == 0 && !exists(clockFile) {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("the open gaps and the week's spend, read from the run history: %w", err))
	}
	now := time.Now()
	var clock formerClock
	raw, err := os.ReadFile(clockFile)
	if err == nil {
		err = json.Unmarshal(raw, &clock)
	}
	var left []error
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		left = append(left, leftAsIs(fmt.Errorf("when the routines began listening, for their gaps: %w", err)))
	}
	ticked := now
	if clock.Ticked != nil {
		ticked = *clock.Ticked
	}
	for n := range installed[*automation](g) {
		if err := a.gapsFromHistory(g, n, clock.On[n.name], ticked, now); err != nil {
			left = append(left, leftAsIs(fmt.Errorf("%s's gaps, read from the run history: %w", n.name, err)))
		}
	}
	if err := a.weekOfSpendFromHistory(g, now); err != nil {
		left = append(left, leftAsIs(fmt.Errorf("the week's spend, read from the run history: %w", err)))
	}
	return errors.Join(append(left, g.save())...)
}

func (a *App) weekOfSpendFromHistory(g *graph, now time.Time) error {
	hooks, err := history.Hooks(a.Layout.History())
	errs := []error{err}
	spends := g.spending().spends()
	had := spends.Kept()
	for _, hook := range hooks {
		runs, err := a.runsOf(hook)
		var week []history.Entry
		if err == nil {
			week, err = runs.From(now.Add(-usage.Week))
		}
		errs = append(errs, err)
		for _, e := range week {
			s := spentOn(&e)
			if s == nil || slices.ContainsFunc(had, s.isFor) {
				continue
			}
			_, err := spends.Append(*s)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (a *App) gapsFromHistory(g *graph, n *automation, on formerListening, ticked, now time.Time) error {
	def := n.runnable()
	if def == nil || !def.Config.StandsAlone {
		return nil
	}
	var marks formerGapMarks
	if raw := g.untaken.all()[n.Key()]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &marks); err != nil {
			return err
		}
	}
	from := now.Add(-def.Config.CatchUpWindow)
	errs := []error{n.linesStandAlone(from)}
	if c := def.Config; def.On == nil && on.Schedule == c.Schedule {
		var ran []history.Entry
		errs = append(errs, n.ranSince(from, func(e *history.Entry) { ran = append(ran, *e) }))
		for at := range c.Schedule.Back(occurrence.Later(on.Since, from), ticked) {
			if !on.off(at) && !slices.ContainsFunc(ran, func(r history.Entry) bool { return r.Occurrence == occurrence.Key(at) }) {
				_, err := n.history().runs.Append(wasPassedOver(occurrence.At(n.name, occurrence.OnEvent, at)).asALine())
				errs = append(errs, err)
			}
		}
	}
	told := n.toldOfGaps().backfilling(slices.DeleteFunc(marks.Backfilled, func(at time.Time) bool { return !marks.Dismissed[occurrence.Key(at)].IsZero() }), now)
	errs = append(errs, g.writer.apply(migrated(func(w state.Write) error {
		return n.told.Holds(w, told.with(toldOfGaps{Dismissed: slices.Collect(maps.Keys(marks.Dismissed))}))
	})))
	return errors.Join(errs...)
}

func (n *automation) linesStandAlone(from time.Time) error {
	runs := n.history().runs
	ran, err := runs.From(from)
	errs := []error{err}
	for _, e := range ran {
		if e.Ended() && e.IsDue() && e.Outcome != runstatus.OutcomeSuccess && !e.StandsAlone {
			e.StandsAlone = true
			errs = append(errs, runs.Change(e))
		}
	}
	return errors.Join(errs...)
}
