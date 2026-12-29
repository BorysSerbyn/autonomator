package plugins

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
	"github.com/BorysSerbyn/autonomator/core/internal/names"
	"github.com/BorysSerbyn/autonomator/core/internal/permissions"
)

const File = "plugin.yaml"

type fileKeys struct {
	installation.Keys `yaml:",inline"`
	AccountOf         string `yaml:"accountOf,omitempty"`
	mcp.ServerSpec    `yaml:",inline"`
	Permissions       []string `yaml:"permissions,omitempty"`
	Datasets          []string `yaml:"datasets,omitempty"`
}

func Parse(name, path, source string) (Definition, error) {
	var f fileKeys
	if !names.OfAFolder(name) {
		return Definition{}, fmt.Errorf("%q can't name a plugin: it's a folder's name", name)
	}
	file, err := installation.Read(name, path, source, &f, &f.Keys)
	if err != nil {
		return Definition{}, err
	}
	d := Definition{File: file, AccountOf: f.AccountOf, Spec: f.ServerSpec, Datasets: f.Datasets}
	if d.AccountOf != "" {
		switch {
		case !reflect.DeepEqual(f, fileKeys{Keys: f.Keys, AccountOf: f.AccountOf}):
			return Definition{}, fmt.Errorf("%s: accountOf takes everything from the plugin it's an account of: only name and description go beside it", File)
		case !names.OfAFolder(d.AccountOf) || d.AccountOf == name:
			return Definition{}, fmt.Errorf("%s: accountOf: the name of another plugin", File)
		}
		return d, nil
	}
	if err := ValidateServer(name, d.Spec); err != nil {
		return Definition{}, fmt.Errorf("%s: %w", File, err)
	}
	if c := d.Spec.Command; isRelative(c) && !insideDir(".", c) {
		return Definition{}, fmt.Errorf("%s: command %q points outside the folder", File, c)
	}
	if err := installation.CheckUsed(File, "datasets", "a dataset", d.Datasets); err != nil {
		return Definition{}, err
	}
	d.Permissions, err = permissions.Check(File, f.Permissions)
	return d, err
}

func Source(description string, spec mcp.ServerSpec, permissions []string) (string, error) {
	return sourceOf(fileKeys{Keys: installation.Keys{Description: description}, ServerSpec: spec, Permissions: permissions})
}

func AccountSource(of string) (string, error) { return sourceOf(fileKeys{AccountOf: of}) }

func sourceOf(f fileKeys) (string, error) {
	raw, err := yaml.Marshal(f)
	return string(raw), err
}

const pathSeparators = "/" + string(filepath.Separator)

func isRelative(command string) bool {
	return !filepath.IsAbs(command) && strings.ContainsAny(command, pathSeparators)
}

func insideDir(base, rel string) bool {
	r, err := filepath.Rel(base, filepath.Join(base, rel))
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}
