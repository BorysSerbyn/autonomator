// Package web is the relay's web app (a PWA), embedded in its binary.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var files embed.FS

// Files are the app's files, served from the root.
var Files, _ = fs.Sub(files, "static")
