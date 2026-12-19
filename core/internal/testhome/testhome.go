package testhome

import (
	"os"
	"path/filepath"
)

const isolated = "PT_ISOLATED_HOME"

func Isolated() bool { return os.Getenv(isolated) != "" }

func Isolate() (dir string, err error) {
	dir, err = os.MkdirTemp("", "pt-home-")
	if err != nil {
		return "", err
	}
	for name, sub := range map[string]string{
		"HOME": "", "USERPROFILE": "", "APPDATA": "AppData/Roaming", "LOCALAPPDATA": "AppData/Local",
		"XDG_CONFIG_HOME": ".config", "XDG_DATA_HOME": ".local/share", "XDG_STATE_HOME": ".local/state",
		"CLAUDE_CONFIG_DIR": ".claude", "CODEX_HOME": ".codex",
	} {
		path := filepath.Join(dir, filepath.FromSlash(sub))
		if err := os.MkdirAll(path, 0o700); err != nil {
			return dir, err
		}
		if err := os.Setenv(name, path); err != nil {
			return dir, err
		}
	}
	return dir, os.Setenv(isolated, dir)
}
