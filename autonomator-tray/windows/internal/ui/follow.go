package ui

import (
	"context"

	"fyne.io/fyne/v2"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/cli"
)

type Follow func(ctx context.Context, on func(line []byte), args ...string)

type followsWhileShown struct{ stop context.CancelFunc }

func (f *followsWhileShown) whileShown(follow func(ctx context.Context)) {
	if f.stop == nil {
		ctx, stop := context.WithCancel(context.Background())
		f.stop = stop
		follow(ctx)
	}
}

func (f *followsWhileShown) Left() {
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
}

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
