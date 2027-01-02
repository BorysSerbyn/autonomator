package engine

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func onlyWhatCantBeRebuilt(a *App, _ secrets.Store) error {
	if a.graph == nil && exists(a.Layout.in("scheduler-state.json")) {
		return leftAsIs(fmt.Errorf("what the clock had ticked up to: %w", errLeftForDaemon))
	}
	return errors.Join(a.moveOutToTheGraph(formerClockKey, (*graph).listeningSince), a.moveOutToTheGraph(formerToldKey, (*graph).stillRed))
}

func (g *graph) listeningSince(raw json.RawMessage) error {
	var former struct {
		Ticked *time.Time `json:"ticked"`
	}
	if err := json.Unmarshal(raw, &former); err != nil {
		return err
	}
	if former.Ticked == nil {
		return nil
	}
	for n := range installed[*automation](g) {
		def := n.runnable()
		if def == nil || def.Config.Schedule == "" || !n.enabled() {
			continue
		}
		since := *former.Ticked
		if r := n.lastRun(); r != nil && (r.FinishedAt == nil || !r.FinishedAt.Before(since)) {
			since = occurrence.Earlier(since, *cmp.Or(r.For, &r.StartedAt))
		}
		if err := g.writer.apply(migrated(func(w state.Write) error {
			return n.onSince.Holds(w, occurrence.OnSince{ListensTo: def.listensTo(), Since: since})
		})); err != nil {
			return err
		}
	}
	return nil
}

func (g *graph) stillRed(raw json.RawMessage) error {
	var former formerTold
	if err := json.Unmarshal(raw, &former); err != nil {
		return err
	}
	var errs []error
	for _, key := range former.Told {
		errs = append(errs, g.alreadyTold(g.thingsOf(key)))
	}
	return errors.Join(errs...)
}

func (g *graph) alreadyTold(keys []string) error {
	tool := g.notifyTool()
	known := tool.toldRed()
	var errs []error
	for _, key := range keys {
		if !slices.Contains(known, key) {
			known = append(known, key)
			told := reporters.Notice{Notification: notifications.Notification{At: time.Now()}, About: key, Red: true}
			errs = append(errs, g.writer.apply(migrated(func(w state.Write) error {
				return tool.sent.Change(w, func(sent sentNotices) error { _, err := sent.Append(told); return err })
			})))
		}
	}
	return errors.Join(errs...)
}
