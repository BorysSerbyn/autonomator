package engine_test

import (
	"testing"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/engine/enginetest"
	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

// The settings' defaults are what's kept when they can't be read.
func TestNotificationKeepDefaults(t *testing.T) {
	for _, s := range settings.Registry {
		switch s.Key {
		case "notifications.max-kept":
			if s.Default != notifications.DefaultKeep.Count {
				t.Errorf("max-kept default %v", s.Default)
			}
		case "notifications.retention-days":
			if s.Default != int(notifications.DefaultKeep.For/(24*time.Hour)) {
				t.Errorf("retention-days default %v", s.Default)
			}
		}
	}
}

// The app keeps as many notifications as notifications.max-kept says: an
// update's notification past it drops the oldest.
func TestNotificationKeepSetting(t *testing.T) {
	a, _ := enginetest.Fixture(t, nil, nil)
	store := settings.Store{Path: a.Layout.Config()}
	if _, err := store.Set("notifications.max-kept", "10"); err == nil {
		t.Fatal("max-kept under its minimum")
	}
	if _, err := store.Set("notifications.max-kept", "50"); err != nil {
		t.Fatal(err)
	}
	for range 55 {
		a.RecordUpdate("Updated", "")
	}
	if f, _ := notifications.Load(a.Layout.Notifications()); len(f.Notifications) != 50 {
		t.Fatalf("kept %d, want 50", len(f.Notifications))
	}
}
