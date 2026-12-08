// autono-relay shows cores' status read-only, from their serve over SSH, to a browser.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata" // times in TZ's zone where the system has no zoneinfo (a minimal container)

	"github.com/BorysSerbyn/autonomator/relay/internal/cli"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
)

// version and releases are set by the build.
var (
	version  = "dev"
	releases = "https://github.com/BorysSerbyn/autonomator"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	app := &cli.App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Version: version, Paths: config.DefaultPaths(), Transport: cli.SSH, Releases: releases}
	code := app.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
