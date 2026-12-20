package store

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

var AppFields = []programs.Field{
	{Name: "running", Type: "path", Description: "Required. The script that says whether it's running: exit 0 when it is, 1 when it isn't; any other exit is an error, not an answer. Relative to this file's folder (or absolute); it's copied when the app is added."},
	{Name: "start", Type: "path", Description: "Required. The script that opens it, likewise."},
	{Name: "stop", Type: "path", Description: "Required. The script that quits it, likewise."},
	{Name: "description", Type: "string", Description: "What it is, in a line."},
	{Name: "name", Type: "string", Description: "Its name; when given, it must be the name it's added as."},
}

func AppsIn(store string) programs.Folder[apps.Definition] {
	return programs.Folder[apps.Definition]{Dir: store, Noun: "app", Create: "add", Read: loadApp,
		File: func(dir string) string { return filepath.Join(dir, apps.File) },
		Check: func(name, from string, raw []byte) (string, []string, error) {
			d, err := apps.Parse(name, from, string(raw))
			return apps.File, []string{programs.Beside(from, d.Running), programs.Beside(from, d.Start), programs.Beside(from, d.Stop)}, err
		}}
}

func loadApp(dir string) (apps.Definition, error) {
	path := filepath.Join(dir, apps.File)
	raw, err := os.ReadFile(path)
	if err != nil {
		return apps.Definition{}, err
	}
	d, err := apps.Parse(filepath.Base(dir), path, string(raw))
	if err != nil {
		return apps.Definition{}, err
	}
	d.Running, d.Start, d.Stop = filepath.Join(dir, filepath.Base(d.Running)), filepath.Join(dir, filepath.Base(d.Start)), filepath.Join(dir, filepath.Base(d.Stop))
	for _, script := range []string{d.Running, d.Start, d.Stop} {
		if info, err := os.Stat(script); err != nil || !info.Mode().IsRegular() {
			return apps.Definition{}, fmt.Errorf("its script %s is missing: add it again", script)
		}
	}
	return d, nil
}
