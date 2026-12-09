package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
)

//go:embed static templates
var files embed.FS

var Static, _ = fs.Sub(files, "static")

var Templates, _ = fs.Sub(files, "templates")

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
