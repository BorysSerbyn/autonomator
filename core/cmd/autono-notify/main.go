package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/BorysSerbyn/autonomator/core/internal/notifier"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := notifier.NewCommand().ExecuteContext(ctx)
	stop()
	if err != nil {
		os.Exit(1)
	}
}
