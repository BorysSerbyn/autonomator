package engine

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

type setupNotifier struct {
	told    []string
	started bool
}

func (n *setupNotifier) record(a *App, left []string, now time.Time) {
	news := slices.ContainsFunc(left, func(step string) bool { return !slices.Contains(n.told, step) })
	done := len(left) == 0 && (len(n.told) > 0 || !n.started)
	n.told, n.started = slices.Clone(left), true
	var err error
	switch {
	case news:
		_, err = addNotification(a.Layout, setupNotification(left), now)
	case done:
		err = notifications.DropSetup(a.Layout.Notifications())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning: could not record a notification:", err)
	}
}

func setupNotification(left []string) notifications.Notification {
	return notifications.Notification{
		Source: notifications.SourceSystem, Target: runstatus.Target{Action: "show-setup"},
		Title: "Finish setting up " + product.Name,
		Body:  "Still to do: " + strings.Join(left, ", "),
	}
}
