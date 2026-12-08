// Package web is the relay's web app (a PWA): its pages' templates and its
// static files, embedded in its binary.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
)

//go:embed static templates
var files embed.FS

// Static are the files anyone may fetch, none holding data.
var Static, _ = fs.Sub(files, "static")

// Templates are the pages, each rendered with layout.html.
var Templates, _ = fs.Sub(files, "templates")

// Version changes with any static file: pages ask for them with it, so a
// browser can keep them for good.
var Version = func() string {
	h := sha256.New()
	_ = fs.WalkDir(Static, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(Static, path)
			h.Write([]byte(path))
			h.Write(b)
		}
		return err
	})
	return hex.EncodeToString(h.Sum(nil))[:12]
}()
