package providers

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/atomicfile"
	"github.com/BorysSerbyn/autonomator/core/internal/installation"
	"github.com/BorysSerbyn/autonomator/core/internal/llm"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
	"github.com/BorysSerbyn/autonomator/core/internal/llm/registry"
	"github.com/BorysSerbyn/autonomator/core/internal/programs"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/settings"
	"github.com/BorysSerbyn/autonomator/core/internal/usage"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type provider struct {
	name            string
	fields, ignores []settings.Field
}

func at(name, url string) provider {
	on := registry.Of(name, api.Connection{URL: url}, llm.Env{})
	return provider{name, slices.Concat(on.Info().Fields, on.Usage().Fields()), on.Info().Ignores}
}

func (p provider) all() []settings.Field { return slices.Concat(p.fields, p.ignores) }

func (p provider) knows(field string) (settings.Setting, error) {
	defs := settings.FieldSettings("", nil, p.all())
	if i := slices.IndexFunc(defs, func(s settings.Setting) bool { return s.Key == field }); i >= 0 {
		return defs[i], nil
	}
	if len(defs) == 0 {
		return settings.Setting{}, fmt.Errorf("the provider %s has no %q: nothing about it is set in its file but its description", p.name, field)
	}
	return settings.Setting{}, fmt.Errorf("a provider has no %q (it has %s)", field, strings.Join(settings.FieldNames(p.all()), ", "))
}

func (p provider) takes(field string) error {
	if _, err := p.knows(field); err != nil {
		return err
	}
	if slices.Contains(settings.FieldNames(p.ignores), field) {
		return fmt.Errorf("%s does nothing on the provider %s (it takes %s)", field, p.name, strings.Join(settings.FieldNames(p.fields), ", "))
	}
	return nil
}

func TakesAURL(name string) bool { return at(name, "").takes(api.URLField) == nil }

func Check(name string, fields map[string]string) error {
	its := at(name, fields[api.URLField])
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		if err := its.takes(field); err != nil {
			return err
		}
	}
	if !TakesAURL(name) {
		return nil
	}
	return (api.OpenAICompat{BaseURL: fields[api.URLField]}).CheckURL()
}

type Definition struct {
	installation.File
	API      api.Connection
	Limits   usage.Limits
	Settings settings.Values
}

func SettingsOfNew(name, url string) []settings.State {
	source := "{}"
	if url != "" {
		source = api.URLField + ": " + strconv.Quote(url)
	}
	d, err := Parse(name, name+ext, source)
	if err != nil {
		return nil
	}
	return d.Settings.States()
}

type fileKeys struct {
	installation.Keys `yaml:",inline"`
	Fields            map[string]any `yaml:",inline"`
}

const ext = ".yaml"

func Dir(dataDir string) string { return filepath.Join(dataDir, settings.Providers) }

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
	rest, ours := strings.CutPrefix(key, settings.Providers+".")
	name, field, _ = strings.Cut(rest, ".")
	return name, field, ours && name != "" && field != ""
}

func Nameable(name string) error {
	if name == settings.ModelAPI {
		return fmt.Errorf("a provider can't be named %s", name)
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
	url, _ := keys.Fields[api.URLField].(string)
	its, saved := at(name, url), map[string]any{}
	for _, field := range slices.Sorted(maps.Keys(keys.Fields)) {
		if _, err := its.knows(field); err != nil {
			return Definition{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		if v := keys.Fields[field]; v != nil && its.takes(field) == nil {
			saved[settings.OfProvider(name, field)] = v
		}
	}
	vals, err := settings.ValuesOf(settings.FieldSettings(settings.OfProvider(name, ""), nil, its.fields), saved)
	if err != nil {
		return Definition{}, err
	}
	return Definition{File: file, Settings: vals, Limits: usage.LimitsIn(vals, settings.OfProvider(name, "")), API: api.ConnectionIn(vals, func(field string) string { return settings.OfProvider(name, field) })}, nil
}

func Write(dir, name string, fields map[string]string) error {
	return edit(dir, name, true, func(file *yaml.Node) error {
		if !TakesAURL(name) && yamlfile.Get(file, "description") == nil {
			what := registry.Of(name, api.Connection{}, llm.Env{}).Info().Description
			yamlfile.Set(file, "description", &yaml.Node{Kind: yaml.ScalarNode, Value: what})
		}
		its := at(name, fields[api.URLField])
		for field := range fields {
			if _, err := its.knows(field); err != nil {
				return err
			}
		}
		for _, f := range its.all() {
			value, given := fields[f.Name]
			if !given && f.Name != api.URLField {
				yamlfile.Delete(file, f.Name)
			} else if err := its.puts(file, f.Name, value); err != nil {
				return err
			}
		}
		return nil
	})
}

func Set(dir, name, field, value string) error {
	return edit(dir, name, false, func(file *yaml.Node) error {
		var url string
		if is := yamlfile.Get(file, api.URLField); is != nil {
			url = is.Value
		}
		its := at(name, url)
		if err := its.takes(field); err != nil {
			return err
		}
		if err := its.puts(file, field, value); err != nil || field != api.URLField {
			return err
		}
		return (api.OpenAICompat{BaseURL: yamlfile.Get(file, field).Value}).CheckURL()
	})
}

func Reset(dir, name, field string) error {
	return edit(dir, name, false, func(file *yaml.Node) error {
		if _, err := at(name, "").knows(field); err != nil {
			return err
		}
		if field == api.URLField {
			return said.Errorf("%s needs a URL: set another (`%s`), or remove it (`%s`)", name, said.Cmd("settings", "set", settings.OfProvider(name, field), "<url>"), said.Cmd("providers", "remove", name))
		}
		yamlfile.Delete(file, field)
		return nil
	})
}

func (p provider) puts(file *yaml.Node, field, value string) error {
	def, err := p.knows(field)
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
