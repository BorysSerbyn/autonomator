package ui

import (
	"context"

	"fyne.io/fyne/v2"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

type Follow func(ctx context.Context, on func(line []byte), args ...string)

func Following(c cli.CLI) Follow {
	return func(ctx context.Context, on func(line []byte), args ...string) {
		go c.Follow(ctx, func(line []byte) {
			fyne.Do(func() {
				if ctx.Err() == nil {
					on(line)
				}
			})
		}, args...)
	}
}
