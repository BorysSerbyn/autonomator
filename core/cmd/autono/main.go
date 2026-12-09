package main

import (
	"os"

	"github.com/BorysSerbyn/autonomator/core/autonomator"
	"github.com/BorysSerbyn/autonomator/core/pluginapi"
	"github.com/BorysSerbyn/autonomator/core/plugins/notify"
)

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
