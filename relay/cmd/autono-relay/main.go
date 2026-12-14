package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata"

	"github.com/BorysSerbyn/autonomator/relay/internal/cli"
	"github.com/BorysSerbyn/autonomator/relay/internal/config"
)

var (
	version  = "dev"
	releases = "https://github.com/BorysSerbyn/autonomator"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	app := &cli.App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Version: version, Paths: config.DefaultPaths(), Transport: cli.SSH, Releases: releases,
		Exec: func(path string, env []string) error { return syscall.Exec(path, os.Args, env) }}
	code := app.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
