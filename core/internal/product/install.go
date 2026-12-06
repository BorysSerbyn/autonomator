package product

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Templates is where the app's templates are: bundled next to the binary
// (TemplatesDir, relative to the executable), or the source checkout's
// in a development build.
func Templates() (string, error) {
	if dir := TemplatesDir; dir != "" {
		if filepath.IsAbs(dir) {
			return dir, nil
		}
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil { // the CLI is a symlink into the app
			return "", err
		}
		return filepath.Join(filepath.Dir(exe), dir), nil
	}
	if SourceDir != "" {
		return filepath.Join(SourceDir, "templates"), nil
	}
	return "", errors.New("this build doesn't know where its templates are")
}

// Server is whether this is a server install: INSTALL_KIND in the install.env beside the templates (tests replace it).
var Server = sync.OnceValue(func() bool {
	templates, err := Templates()
	return err == nil && installKind(filepath.Join(filepath.Dir(templates), "install.env")) == "server"
})

func installKind(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "INSTALL_KIND="); ok {
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}
