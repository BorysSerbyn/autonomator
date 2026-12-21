package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

const formerCoreKey = "core"

func notificationsOnTheirNodes(a *App, _ secrets.Store) error {
	if a.graph == nil {
		if states, err := atomicfile.ReadStates(a.Layout.State()); err != nil || states[formerCoreKey] == nil {
			return nil
		}
	}
	g, err := a.state()
	if err != nil {
		return leftAsIs(fmt.Errorf("the notifications kept on the app's node: %w", err))
	}
	g.mu.Lock()
	raw, ok := g.saved[formerCoreKey]
	g.mu.Unlock()
	if !ok {
		return nil
	}
	var old struct {
		Notifications struct {
			Notifications []formerNotification `json:"notifications"`
		} `json:"notifications"`
	}
	if err := json.Unmarshal(raw, &old); err != nil {
		return leftAsIs(fmt.Errorf("state.json's entry for the app's node: %w", err))
	}
	if err := moveToTheTool(g, old.Notifications.Notifications); err != nil {
		return leftAsIs(fmt.Errorf("the notifications kept on the app's node: %w", err))
	}
	g.mu.Lock()
	delete(g.saved, formerCoreKey)
	g.mu.Unlock()
	return g.save()
}

type formerNotification struct {
	notifications.Notification
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
}

func moveToTheTool(g *graph, ns []formerNotification) error {
	told := g.notifyTool().notices()
	had, err := told.From(time.Time{})
	if err != nil {
		return err
	}
	waiting := g.waiting()
	var errs []error
	for _, n := range ns {
		i := slices.IndexFunc(had, func(h notifications.Notification) bool {
			return h.At.Equal(n.At) && h.Source == n.Source && h.Hook == n.Hook && h.Title == n.Title && h.Body == n.Body
		})
		filed := n.Notification
		if i >= 0 {
			filed = had[i]
		} else if filed, err = told.Append(n.Notification); err != nil {
			errs = append(errs, err, told.Drop(filed.ID))
			continue
		}
		if asker, ok := g.installedOwner(n.Hook).(keepsWaitingNotices); ok && n.Acknowledge && n.AcknowledgedAt == nil && !waiting[filed.ID] {
			asker.waitingNotices().add(filed.ID)
		}
	}
	return errors.Join(errs...)
}
