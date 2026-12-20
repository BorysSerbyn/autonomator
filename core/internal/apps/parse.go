package apps

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
)

const File = "app.yaml"

type fileKeys struct {
	installation.Keys `yaml:",inline"`
	Running           string `yaml:"running"`
	Start             string `yaml:"start"`
	Stop              string `yaml:"stop"`
}

func Parse(name, path, source string) (Definition, error) {
	var f fileKeys
	file, err := installation.Describe("an app", name, path, source, &f, &f.Keys)
	if err != nil {
		return Definition{}, err
	}
	scripts := []string{filepath.Base(f.Running), filepath.Base(f.Start), filepath.Base(f.Stop)}
	switch {
	case strings.TrimSpace(f.Running) == "" || strings.TrimSpace(f.Start) == "" || strings.TrimSpace(f.Stop) == "":
		return Definition{}, fmt.Errorf("%s: running, start and stop are required (the scripts that say whether it's running, open it and quit it, relative to %s)", File, File)
	case len(slices.Compact(slices.Sorted(slices.Values(scripts)))) < len(scripts):
		return Definition{}, fmt.Errorf("%s: running, start and stop are three scripts, with different file names", File)
	case slices.Contains(scripts, File):
		return Definition{}, fmt.Errorf("%s: a script can't be called %s", File, File)
	}
	return Definition{File: file, Running: f.Running, Start: f.Start, Stop: f.Stop}, nil
}
