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
	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/occurrence"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
	"github.com/BorysSerbyn/autonomator/core/internal/streams"
)

const (
	formerClockKey     = "stream:the clock"
	formerInstalledKey = "installed app"
)

func onlyWhatCantBeRebuilt(a *App, _ secrets.Store) error {
	return a.convertSaved(func(g *graph) error {
		g.dropUnread()
		return errors.Join(g.moveOut(formerClockKey, g.listeningSince), g.moveOut(formerToldKey, g.stillRed), g.cursorsOnly())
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
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.saved, key)
	return nil
}

func (g *graph) dropUnread() {
	g.mu.Lock()
	defer g.mu.Unlock()
	maps.DeleteFunc(g.saved, func(key string, _ json.RawMessage) bool {
		return key == formerInstalledKey || strings.HasPrefix(key, automationKey) && !g.app.Layout.isAThing(key)
	})
}

func (g *graph) cursorsOnly() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var errs []error
	for key := range g.saved {
		if !strings.HasPrefix(key, streamKey) || key == formerClockKey || g.app.Layout.isAThing(key) {
			continue
		}
		v, err := atomicfile.Load[savedStream](g.saved, key)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if v.Read = (streams.AcrossRestarts{Cursor: v.Read.Cursor}); v.isEmpty() {
			delete(g.saved, key)
			continue
		}
		g.saved[key], err = json.Marshal(v)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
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
	tool := g.notifyTool()
	known := tool.toldRed()
	var errs []error
	for _, key := range former.Told {
		if !slices.Contains(known, key) {
			_, err := tool.notices().Append(reporters.Notice{Notification: notifications.Notification{At: time.Now()}, About: key, Red: true})
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
