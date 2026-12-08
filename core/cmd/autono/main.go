// Command autono is the Autonomator CLI and backend: the engine
// (autonomator) with the notify plugin. Routines use it and the MCP servers
// added with `autono plugins add`.
package main

import (
	"os"

	"github.com/BorysSerbyn/autonomator/core/autonomator"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
	"github.com/BorysSerbyn/autonomator/core/plugins/notify"
)

// app is Autonomator. The Makefile and install.sh say the same; a test
// keeps them in step.
var app = autonomator.App{
	Name:           "Autonomator",
	Command:        "autono",
	Folder:         "autonomator",
	BundlePrefix:   "dev",
	ReleaseRepo:    "BorysSerbyn/autonomator",
	PublicReleases: true,
	BugReports:     "BorysSerbyn/autonomator",
	Plugins:        []pluginapi.Plugin{notify.Plugin()},
}

func main() {
	if err := autonomator.Main(app); err != nil {
		os.Exit(1)
	}
}
