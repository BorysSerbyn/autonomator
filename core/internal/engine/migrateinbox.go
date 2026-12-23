package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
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
	sent := g.notifyTool().notices()
	had, err := sent.From(time.Time{})
	if err != nil {
		return err
	}
	var errs []error
	for _, n := range ns {
		if slices.ContainsFunc(had, func(h reporters.Notice) bool {
			return h.At.Equal(n.At) && h.Source == n.Source && h.Hook == n.Hook && h.Title == n.Title && h.Body == n.Body
		}) {
			continue
		}
		if err := sent.Refile(reporters.Notice{Notification: n.Notification}); err != nil {
			errs = append(errs, err)
			continue
		}
		if asker, ok := g.installedOwner(n.Hook).(keepsWaitingNotices); ok && n.Acknowledge && n.AcknowledgedAt == nil {
			asker.waitingNotices().add(n.ID)
		}
	}
	return errors.Join(errs...)
}
