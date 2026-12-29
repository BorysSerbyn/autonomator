package providers

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type Definition struct {
	installation.File
	API      api.Connection
	Settings settings.Values
}

type fileKeys struct {
	installation.Keys `yaml:",inline"`
	Fields            map[string]any `yaml:",inline"`
}

const ext = ".yaml"

func Dir(dataDir string) string { return filepath.Join(dataDir, api.Settings) }

func Path(dir, name string) string { return filepath.Join(dir, name+ext) }

func Names(dir string) ([]string, error) {
	files, err := programs.Files(dir)
	var out []string
	for _, f := range files {
		if name, ok := strings.CutSuffix(f, ext); ok {
			out = append(out, name)
		}
	}
	return out, err
}

func OnDisk(dir, name string) (string, error) { return programs.OnDisk(Path(dir, name)) }

func ReadIn(dir, name string) (Definition, error) {
	raw, err := os.ReadFile(Path(dir, name))
	if err != nil {
		return Definition{}, err
	}
	return Parse(name, Path(dir, name), string(raw))
}

func SettingOf(key string) (name, field string, ok bool) {
	rest, ours := strings.CutPrefix(key, api.Settings+".")
	name, field, _ = strings.Cut(rest, ".")
	return name, field, ours && name != "" && field != ""
}

func Nameable(name string) error {
	if slices.Contains(settings.BackendKinds(), name) {
		return fmt.Errorf("%s can't name a model API: it's a kind of backend", name)
	}
	return installation.Nameable("a provider", name)
}

func Parse(name, path, source string) (Definition, error) {
	if err := Nameable(name); err != nil {
		return Definition{}, err
	}
	var keys fileKeys
	file, err := installation.Read(name, path, source, &keys, &keys.Keys)
	if err != nil {
		return Definition{}, err
	}
	saved := map[string]any{}
	for _, field := range slices.Sorted(maps.Keys(keys.Fields)) {
		if _, err := fieldNamed(field); err != nil {
			return Definition{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		if v := keys.Fields[field]; v != nil {
			saved[api.Setting(name, field)] = v
		}
	}
	vals, err := settings.ValuesOf(settings.FieldSettings(api.Setting(name, ""), nil, api.Fields), saved)
	if err != nil {
		return Definition{}, err
	}
	return Definition{File: file, Settings: vals, API: api.ConnectionIn(vals, func(field string) string { return api.Setting(name, field) })}, nil
}

func fieldNamed(name string) (settings.Setting, error) {
	defs := settings.FieldSettings("", nil, api.Fields)
	if i := slices.IndexFunc(defs, func(s settings.Setting) bool { return s.Key == name }); i >= 0 {
		return defs[i], nil
	}
	return settings.Setting{}, fmt.Errorf("a provider has no %q (it has %s)", name, strings.Join(settings.FieldNames(api.Fields), ", "))
}

func Write(dir, name string, fields map[string]string) error {
	return edit(dir, name, true, func(file *yaml.Node) error {
		for _, f := range api.Fields {
			value, given := fields[f.Name]
			if !given && f.Name != api.URLField {
				yamlfile.Delete(file, f.Name)
			} else if err := put(file, f.Name, value); err != nil {
				return err
			}
		}
		return nil
	})
}

func Set(dir, name, field, value string) error {
	return edit(dir, name, false, func(file *yaml.Node) error { return put(file, field, value) })
}

func Reset(dir, name, field string) error {
	return edit(dir, name, false, func(file *yaml.Node) error {
		if _, err := fieldNamed(field); err != nil {
			return err
		}
		if field == api.URLField {
			return put(file, field, "")
		}
		yamlfile.Delete(file, field)
		return nil
	})
}

func put(file *yaml.Node, field, value string) error {
	def, err := fieldNamed(field)
	if err != nil {
		return err
	}
	v, err := def.Parse(value)
	if err != nil {
		return err
	}
	var node yaml.Node
	if err := node.Encode(v); err != nil {
		return err
	}
	yamlfile.Set(file, field, &node)
	return nil
}

func edit(dir, name string, evenIfBroken bool, in func(file *yaml.Node) error) error {
	if err := Nameable(name); err != nil {
		return err
	}
	path := Path(dir, name)
	was, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	text, err := yamlfile.Edited(was, in)
	if err == nil {
		_, err = Parse(name, path, string(text))
	}
	if err != nil && evenIfBroken {
		if text, err = yamlfile.Edited(nil, in); err == nil {
			_, err = Parse(name, path, string(text))
		}
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, text)
}

func Delete(dir, name string) error { return os.Remove(Path(dir, name)) }
