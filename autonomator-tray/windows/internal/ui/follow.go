package ui

import (
	"context"

	"fyne.io/fyne/v2"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

type Follow func(ctx context.Context, detail string, on func(*contract.RunStatus))

func Following(c cli.CLI) Follow {
	return func(ctx context.Context, detail string, on func(*contract.RunStatus)) {
		go c.Follow(ctx, detail, func(s *contract.RunStatus) {
			fyne.Do(func() {
				if ctx.Err() == nil {
					on(s)
				}
			})
		})
	}
}
