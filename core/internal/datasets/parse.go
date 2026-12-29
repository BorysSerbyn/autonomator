package datasets

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
)

const File = "dataset.yaml"

type fileKeys struct {
	installation.Keys `yaml:",inline"`
	Version           int                 `yaml:"version"`
	Files             map[string]kindKeys `yaml:"files"`
	Migrate           string              `yaml:"migrate"`
}

type kindKeys struct {
	Path   string    `yaml:"path"`
	Schema yaml.Node `yaml:"schema"`
	Keep   string    `yaml:"keep"`
}

func Parse(name, path, source string) (Definition, error) {
	var f fileKeys
	file, err := installation.Describe("a dataset", name, path, source, &f, &f.Keys)
	if err != nil {
		return Definition{}, err
	}
	switch {
	case f.Version < 1:
		return Definition{}, fmt.Errorf("%s: version is required: a whole number, 1 to begin with", File)
	case len(f.Files) == 0:
		return Definition{}, fmt.Errorf("%s: files is required: each kind of file it keeps, with its path, schema and keep", File)
	case f.Migrate != "" && f.Version == 1:
		return Definition{}, fmt.Errorf("%s: migrate converts the files of an earlier version, and there's none before version 1", File)
	case f.Migrate != "" && filepath.Base(f.Migrate) == File:
		return Definition{}, fmt.Errorf("%s: the migrate script can't be called %s", File, File)
	}
	d := Definition{File: file, Version: f.Version, Migrate: f.Migrate}
	for _, called := range slices.Sorted(maps.Keys(f.Files)) {
		k, err := kindFrom(called, f.Files[called])
		if err != nil {
			return Definition{}, fmt.Errorf("%s: files.%s: %w", File, called, err)
		}
		for _, other := range d.Kinds {
			if canShareAFile(other.Path, k.Path) {
				return Definition{}, fmt.Errorf("%s: a file could be both of %s (%s) and of %s (%s): give them paths that can't be the same", File, other.Name, other.Path, k.Name, k.Path)
			}
		}
		d.Kinds = append(d.Kinds, k)
	}
	return d, nil
}

func kindFrom(name string, keys kindKeys) (Kind, error) {
	if !names.Valid(name) {
		return Kind{}, fmt.Errorf("a kind's name is lowercase letters, digits and dashes")
	}
	if err := checkPattern(keys.Path); err != nil {
		return Kind{}, err
	}
	keep, err := keepIn(keys.Keep)
	if err != nil {
		return Kind{}, err
	}
	schema, err := schemaIn(&keys.Schema)
	return Kind{Name: name, Path: keys.Path, Schema: schema, Keep: keep}, err
}

const leastKept = time.Hour

func keepIn(text string) (time.Duration, error) {
	if text == forever {
		return 0, nil
	}
	keep, err := settings.ParseDuration(text)
	if err != nil || keep < leastKept {
		return 0, fmt.Errorf("keep %q: how long its files are kept, such as 14d or 36h, and at least %s; or forever", text, settings.DurationText(leastKept))
	}
	return keep, nil
}
