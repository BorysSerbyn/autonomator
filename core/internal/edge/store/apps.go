package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/apps"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
)

const AppFile = "app.yaml"

type appFileKeys struct {
	fileKeys `yaml:",inline"`
	Running  string `yaml:"running"`
	Start    string `yaml:"start"`
	Stop     string `yaml:"stop"`
}

var AppFields = []programs.Field{
	{Name: "running", Type: "path", Description: "Required. The script that says whether it's running: exit 0 when it is, 1 when it isn't; any other exit is an error, not an answer. Relative to this file's folder (or absolute); it's copied when the app is added."},
	{Name: "start", Type: "path", Description: "Required. The script that opens it, likewise."},
	{Name: "stop", Type: "path", Description: "Required. The script that quits it, likewise."},
	{Name: "description", Type: "string", Description: "What it is, in a line."},
	{Name: "name", Type: "string", Description: "Its name; when given, it must be the name it's added as."},
}

func ParseApp(name, path, source string) (apps.Definition, error) {
	var f appFileKeys
	file, err := described{what: "an app", name: name, path: path, source: source}.read(&f, &f.fileKeys)
	if err != nil {
		return apps.Definition{}, err
	}
	scripts := []string{filepath.Base(f.Running), filepath.Base(f.Start), filepath.Base(f.Stop)}
	switch {
	case strings.TrimSpace(f.Running) == "" || strings.TrimSpace(f.Start) == "" || strings.TrimSpace(f.Stop) == "":
		return apps.Definition{}, fmt.Errorf("%s: running, start and stop are required (the scripts that say whether it's running, open it and quit it, relative to %s)", AppFile, AppFile)
	case len(slices.Compact(slices.Sorted(slices.Values(scripts)))) < len(scripts):
		return apps.Definition{}, fmt.Errorf("%s: running, start and stop are three scripts, with different file names", AppFile)
	case slices.Contains(scripts, AppFile):
		return apps.Definition{}, fmt.Errorf("%s: a script can't be called %s", AppFile, AppFile)
	}
	return apps.Definition{File: file, Running: f.Running, Start: f.Start, Stop: f.Stop}, nil
}

func AppsIn(store string) programs.Folder[apps.Definition] {
	return programs.Folder[apps.Definition]{Dir: store, Noun: "app", Create: "add", Read: loadApp,
		File: func(dir string) string { return filepath.Join(dir, AppFile) },
		Check: func(name, from string, raw []byte) (string, []string, error) {
			d, err := ParseApp(name, from, string(raw))
			return AppFile, []string{programs.Beside(from, d.Running), programs.Beside(from, d.Start), programs.Beside(from, d.Stop)}, err
		}}
}

func loadApp(dir string) (apps.Definition, error) {
	path := filepath.Join(dir, AppFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return apps.Definition{}, err
	}
	d, err := ParseApp(filepath.Base(dir), path, string(raw))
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
