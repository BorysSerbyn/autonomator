package product

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

func Templates() (string, error) {
	if dir := TemplatesDir; dir != "" {
		if filepath.IsAbs(dir) {
			return dir, nil
		}
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil {
			return "", err
		}
		return filepath.Join(filepath.Dir(exe), dir), nil
	}
	if SourceDir != "" {
		return filepath.Join(SourceDir, "templates"), nil
	}
	return "", errors.New("this build doesn't know where its templates are")
}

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
