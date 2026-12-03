package engine

import (
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

// notificationKeep is how many notifications are kept, from the settings
// (notifications.max-kept, notifications.retention-days); their defaults
// when the settings can't be read.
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

// addNotification records one of the app's notifications, keeping what the
// settings keep.
func addNotification(files Layout, n notifications.Notification, now time.Time) (notifications.Notification, error) {
	return notifications.Add(files.Notifications(), n, now, notificationKeep(files))
}
