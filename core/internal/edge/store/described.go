package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type fileKeys struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

type described struct{ what, name, path, source string }

func (d described) read(into any, keys *fileKeys) (installation.File, error) {
	file := filepath.Base(d.path)
	switch {
	case !names.Valid(d.name):
		return installation.File{}, fmt.Errorf("%q can't name %s: lowercase letters, digits and dashes", d.name, d.what)
	case strings.TrimSpace(d.source) == "":
		return installation.File{}, errors.New("the description file is empty")
	}
	if err := yamlfile.DecodeStrict([]byte(d.source), into); err != nil {
		return installation.File{}, fmt.Errorf("%s: %w", file, err)
	}
	if keys.Name != "" && keys.Name != d.name {
		return installation.File{}, fmt.Errorf("%s names it %q, not %q", file, keys.Name, d.name)
	}
	return installation.NewFile(d.name, d.path, keys.Description, d.source), nil
}
