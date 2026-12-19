package store

import (
	"errors"
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type fileKeys struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

func (k *fileKeys) keys() *fileKeys { return k }

func readFile(what, file, name, path, source string, keys interface{ keys() *fileKeys }) (installation.File, error) {
	switch {
	case !names.Valid(name):
		return installation.File{}, fmt.Errorf("%q can't name %s: lowercase letters, digits and dashes", name, what)
	case strings.TrimSpace(source) == "":
		return installation.File{}, errors.New("the description file is empty")
	}
	if err := yamlfile.DecodeStrict([]byte(source), keys); err != nil {
		return installation.File{}, fmt.Errorf("%s: %w", file, err)
	}
	if k := keys.keys(); k.Name != "" && k.Name != name {
		return installation.File{}, fmt.Errorf("%s names it %q, not %q", file, k.Name, name)
	}
	return installation.NewFile(name, path, keys.keys().Description, source), nil
}
