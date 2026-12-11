package apps

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const DescriptionFile = "app.yaml"

type ExternalApp struct {
	Name        string
	Dir, Path   string
	Description string
	Process     string
	Start, Stop string
	Source      string
}

type file struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Process     string `yaml:"process"`
	Start       string `yaml:"start"`
	Stop        string `yaml:"stop"`
}

var Fields = []programs.Field{
	{Name: "process", Type: "string", Description: "Required. The name of its process, as the OS lists it: how it's known to be running."},
	{Name: "start", Type: "path", Description: "Required. The script that opens it, relative to this file's folder (or absolute). It's copied when the app is added."},
	{Name: "stop", Type: "path", Description: "Required. The script that quits it, likewise."},
	{Name: "description", Type: "string", Description: "What it is, in a line."},
	{Name: "name", Type: "string", Description: "Its name; when given, it must be the name it's added as."},
}

func Parse(name, source string) (ExternalApp, error) {
	if err := programs.CheckName("an app", name, source); err != nil {
		return ExternalApp{}, err
	}
	var f file
	if err := yamlfile.DecodeStrict([]byte(source), &f); err != nil {
		return ExternalApp{}, fmt.Errorf("%s: %w", DescriptionFile, err)
	}
	switch {
	case f.Name != "" && f.Name != name:
		return ExternalApp{}, fmt.Errorf("%s names it %q, not %q", DescriptionFile, f.Name, name)
	case strings.TrimSpace(f.Process) == "":
		return ExternalApp{}, fmt.Errorf("%s: process is required (the name of its process, as the OS lists it)", DescriptionFile)
	case strings.TrimSpace(f.Start) == "" || strings.TrimSpace(f.Stop) == "":
		return ExternalApp{}, fmt.Errorf("%s: start and stop are required (the scripts that open and quit it, relative to %s)", DescriptionFile, DescriptionFile)
	case filepath.Base(f.Start) == filepath.Base(f.Stop):
		return ExternalApp{}, fmt.Errorf("%s: start and stop are two scripts, with different file names", DescriptionFile)
	case filepath.Base(f.Start) == DescriptionFile || filepath.Base(f.Stop) == DescriptionFile:
		return ExternalApp{}, fmt.Errorf("%s: a script can't be called %s", DescriptionFile, DescriptionFile)
	}
	return ExternalApp{Name: name, Description: f.Description, Process: f.Process, Start: f.Start, Stop: f.Stop, Source: source}, nil
}

func In(store string) programs.Folder[ExternalApp] {
	return programs.Folder[ExternalApp]{Dir: store, Noun: "app", Create: "add", Read: load,
		File: func(dir string) string { return filepath.Join(dir, DescriptionFile) },
		Check: func(name, from string, raw []byte) (string, []string, error) {
			d, err := Parse(name, string(raw))
			return DescriptionFile, []string{programs.Beside(from, d.Start), programs.Beside(from, d.Stop)}, err
		}}
}

func load(dir string) (ExternalApp, error) {
	path := filepath.Join(dir, DescriptionFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return ExternalApp{}, err
	}
	d, err := Parse(filepath.Base(dir), string(raw))
	if err != nil {
		return ExternalApp{}, err
	}
	d.Dir, d.Path = dir, path
	d.Start, d.Stop = filepath.Join(dir, filepath.Base(d.Start)), filepath.Join(dir, filepath.Base(d.Stop))
	for _, script := range []string{d.Start, d.Stop} {
		if info, err := os.Stat(script); err != nil || !info.Mode().IsRegular() {
			return ExternalApp{}, fmt.Errorf("its script %s is missing: add it again", script)
		}
	}
	return d, nil
}

func Dir(dataDir string) string { return filepath.Join(dataDir, "apps") }
