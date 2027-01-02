package engine

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/internal/reporters"
	"github.com/BorysSerbyn/autonomator/core/internal/looper/state"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/secrets"
)

func notificationsOnTheirNodes(a *App, _ secrets.Store) error {
	return a.moveOutToTheGraph(formerCoreKey, func(g *graph, raw json.RawMessage) error {
		var old struct {
			Notifications struct {
				Notifications []formerNotification `json:"notifications"`
			} `json:"notifications"`
		}
		if err := json.Unmarshal(raw, &old); err != nil {
			return err
		}
		return moveToTheTool(g, old.Notifications.Notifications)
	})
}

type formerNotification struct {
	notifications.Notification
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
}

func moveToTheTool(g *graph, ns []formerNotification) error {
	tool := g.notifyTool()
	had, err := tool.notices().From(time.Time{})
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
		errs = append(errs, g.writer.apply(migrated(func(w state.Write) error {
			if err := tool.sent.Change(w, func(sent sentNotices) error { return sent.Refile(reporters.Notice{Notification: n.Notification}) }); err != nil {
				return err
			}
			if asker, ok := g.installedOwner(n.Hook).(keepsWaitingNotices); ok && n.Acknowledge && n.AcknowledgedAt == nil {
				asker.waitingNotices().add(w, n.ID)
			}
			return nil
		})))
	}
	return errors.Join(errs...)
}
