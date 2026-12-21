package main

import (
	"os"

	"github.com/BorysSerbyn/autonomator/core/autonomator"
)

var app = autonomator.App{
	Name:           "Autonomator",
	Command:        "autono",
	Folder:         "autonomator",
	BundlePrefix:   "dev",
	ReleaseRepo:    "BorysSerbyn/autonomator",
	PublicReleases: true,
	BugReports:     "BorysSerbyn/autonomator",
}

func main() {
	if err := autonomator.Main(app); err != nil {
		os.Exit(1)
	}
}
