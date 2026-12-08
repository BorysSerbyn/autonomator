// Package web is the relay's web app (a PWA): its pages' templates and its
// static files, embedded in its binary.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static templates
var files embed.FS

// Static are the files anyone may fetch, none holding data.
var Static, _ = fs.Sub(files, "static")

// Templates are the pages, each rendered with layout.html.
var Templates, _ = fs.Sub(files, "templates")
