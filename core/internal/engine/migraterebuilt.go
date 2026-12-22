package engine

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerClockKey = "stream:the clock"

func onlyWhatCantBeRebuilt(a *App, _ secrets.Store) error {
	return a.convertSaved(func(g *graph) error {
		err := errors.Join(g.moveOut(formerClockKey, g.listeningSince), g.moveOut(formerToldKey, g.stillRed))
		g.dropSaved(func(key string, raw json.RawMessage) bool {
			return strings.HasPrefix(key, streamKey) && key != formerClockKey && !hasCursor(raw)
		})
		return err
	})
}

func (a *App) convertSaved(convert func(*graph) error) error {
	if a.graph == nil && !exists(a.Layout.State()) && !exists(a.Layout.in("scheduler-state.json")) {
		return nil
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("state.json: %w", err))
	}
	return errors.Join(leftAsIs(convert(g)), g.save())
}

func (g *graph) moveOut(key string, convert func(json.RawMessage) error) error {
	g.mu.Lock()
	raw, saved := g.saved[key]
	g.mu.Unlock()
	if !saved {
		return nil
	}
	if err := convert(raw); err != nil {
		return fmt.Errorf("state.json's entry for %s: %w", key, err)
	}
	g.dropSaved(func(k string, _ json.RawMessage) bool { return k == key })
	return nil
}

func (g *graph) dropSaved(unneeded func(key string, raw json.RawMessage) bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	maps.DeleteFunc(g.saved, func(key string, raw json.RawMessage) bool { return !g.app.Layout.isAThing(key) && unneeded(key, raw) })
}

func hasCursor(raw json.RawMessage) bool {
	v, err := atomicfile.Load[savedStream](atomicfile.States{"": raw}, "")
	return err != nil || v.Read != nil && v.Read.Cursor != ""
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
	for _, n := range installed[*automation](g) {
		def := n.runnable()
		if def == nil || def.Config.Schedule == "" || !n.enabled() {
			continue
		}
		since := *former.Ticked
		if r := n.hook.LastRun(); r != nil && (r.FinishedAt == nil || !r.FinishedAt.Before(since)) {
			since = occurrence.Earlier(since, *cmp.Or(r.For, &r.StartedAt))
		}
		m := n.marked()
		m.Listening = &occurrence.Listening{Schedule: def.Config.Schedule, Since: since}
		n.mark(m)
	}
	return nil
}

func (g *graph) stillRed(raw json.RawMessage) error {
	var former formerTold
	if err := json.Unmarshal(raw, &former); err != nil {
		return err
	}
	if len(former.Told) == 0 {
		return nil
	}
	sent := g.notifyTool().notices()
	all, err := sent.From(time.Time{})
	if err != nil {
		logf("looking for what I was told is red: %v", err)
	}
	var errs []error
	for _, key := range former.Told {
		if slices.ContainsFunc(all, func(n sentNotice) bool { return n.StillRed && n.About == key }) {
			continue
		}
		_, name, _ := strings.Cut(key, ":")
		name = cmp.Or(name, key)
		told := -1
		for i, n := range all {
			if n.Source == notifications.SourceSystem && n.About == "" && !strings.HasSuffix(n.Title, " recovered") && (n.Hook == name || strings.Contains(n.Title, name)) {
				told = i
			}
		}
		if told >= 0 {
			all[told].About, all[told].StillRed = key, true
			errs = append(errs, sent.Change(all[told]))
			continue
		}
		now := time.Now()
		n := notifications.New(notifications.Notification{Source: notifications.SourceSystem, Title: name + " is still red"}, now)
		n.DeliveredAt = &now
		_, err := sent.Append(sentNotice{n, key, true})
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
