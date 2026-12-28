package ui

import (
	"context"

	"fyne.io/fyne/v2"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Follow func(ctx context.Context, on func(*contract.RunStatus), args ...string)

func Following(c cli.CLI) Follow {
	return func(ctx context.Context, on func(*contract.RunStatus), args ...string) {
		go c.Follow(ctx, func(s *contract.RunStatus) {
			fyne.Do(func() {
				if ctx.Err() == nil {
					on(s)
				}
			})
		}, args...)
	}
}

func FollowingNotifications(c cli.CLI) func(ctx context.Context, changed func()) {
	return func(ctx context.Context, changed func()) {
		go c.FollowNotifications(ctx, func([]contract.ListedNotification) {
			fyne.Do(func() {
				if ctx.Err() == nil {
					changed()
				}
			})
		})
	}
}
