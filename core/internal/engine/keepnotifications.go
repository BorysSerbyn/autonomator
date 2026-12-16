package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

func notificationKeep(files Layout) notifications.Keep {
	vals, err := (settings.Store{Path: files.Config()}).Values()
	if err != nil {
		return notifications.DefaultKeep
	}
	return notifications.Keep{
		Count: vals.Int("notifications.max-kept"),
		For:   time.Duration(vals.Int("notifications.retention-days")) * 24 * time.Hour,
	}
}

func addNotification(files Layout, n notifications.Notification, clock func() time.Time) (notifications.Notification, error) {
	return notifications.Add(files.Notifications(), n, clock, notificationKeep(files))
}

func systemBody(s string) string {
	if r := []rune(s); len(r) > 240 {
		return string(r[:240]) + "…"
	}
	return s
}
