package main

import (
	"os"

	"github.com/BorysSerbyn/autonomator/core/autonomator"
)

var app = autonomator.App{
	Name:         "Pages Example",
	Command:      "pages-example",
	Folder:       "pages-example",
	BundlePrefix: "dev",
	ReleaseRepo:  "example/pages",
	Pages: []autonomator.Page{
		{ID: "today", Title: "Today", Icon: "home", Menu: true},
		{ID: "about", Title: "About", Icon: "person"},
	},
	Landing: "today",
}

func main() {
	if err := autonomator.Main(app); err != nil {
		os.Exit(1)
	}
}
