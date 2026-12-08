// autono-relay shows cores' status read-only, from their serve over SSH, to a browser.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/BorysSerbyn/autonomator/relay/internal/cli"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	app := &cli.App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Version: version, Paths: config.DefaultPaths(), Transport: cli.SSH}
	code := app.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
