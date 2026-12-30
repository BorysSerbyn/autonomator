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

func isAnAPI(name string) bool { return settings.BackendKind(name) == settings.ModelAPI }

func fieldsOf(name string) []settings.Field {
	if isAnAPI(name) {
		return slices.Concat(api.Fields, usage.BudgetFields)
	}
	if b, there := registry.Get(name, llm.Env{}); there && b.Usage().Kind() == usage.KindPlan {
		return usage.PlanFields
	}
	return nil
}

func applies(field settings.Setting, to api.Connection) bool {
	budgeted := slices.ContainsFunc(usage.BudgetFields, func(f settings.Field) bool { return strings.HasSuffix(field.Key, "."+f.Name) })
	return !budgeted || api.Protocol(to.URL) == api.AnthropicProtocol
}

type Definition struct {
	installation.File
	API      api.Connection
	Limits   usage.Limits
	Settings settings.Values
}

func (d Definition) Set() []settings.State {
	return slices.DeleteFunc(d.Settings.States(), func(st settings.State) bool { return !applies(st.Setting, d.API) })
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
	return d.Set()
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
	saved := map[string]any{}
	for _, field := range slices.Sorted(maps.Keys(keys.Fields)) {
		if _, err := fieldNamed(name, field); err != nil {
			return Definition{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		if v := keys.Fields[field]; v != nil {
			saved[settings.OfProvider(name, field)] = v
		}
	}
	vals, err := settings.ValuesOf(settings.FieldSettings(settings.OfProvider(name, ""), nil, fieldsOf(name)), saved)
	if err != nil {
		return Definition{}, err
	}
	return Definition{File: file, Settings: vals, Limits: usage.LimitsIn(vals, settings.OfProvider(name, "")), API: api.ConnectionIn(vals, func(field string) string { return settings.OfProvider(name, field) })}, nil
}

func fieldNamed(of, name string) (settings.Setting, error) {
	fields := fieldsOf(of)
	defs := settings.FieldSettings("", nil, fields)
	if i := slices.IndexFunc(defs, func(s settings.Setting) bool { return s.Key == name }); i >= 0 {
		return defs[i], nil
	}
	if len(fields) == 0 {
		return settings.Setting{}, fmt.Errorf("the provider %s has no %q: nothing about it is set in its file but its description", of, name)
	}
	return settings.Setting{}, fmt.Errorf("a provider has no %q (it has %s)", name, strings.Join(settings.FieldNames(fields), ", "))
}

func Write(dir, name string, fields map[string]string) error {
	return edit(dir, name, true, func(file *yaml.Node) error {
		if !isAnAPI(name) && yamlfile.Get(file, "description") == nil {
			what, _, _ := strings.Cut(settings.BackendHelp[name], " (")
			yamlfile.Set(file, "description", &yaml.Node{Kind: yaml.ScalarNode, Value: what})
		}
		for field := range fields {
			if _, err := fieldNamed(name, field); err != nil {
				return err
			}
		}
		for _, f := range fieldsOf(name) {
			value, given := fields[f.Name]
			if !given && f.Name != api.URLField {
				yamlfile.Delete(file, f.Name)
			} else if err := put(file, name, f.Name, value); err != nil {
				return err
			}
		}
		return nil
	})
}

func Set(dir, name, field, value string) error {
	return edit(dir, name, false, func(file *yaml.Node) error {
		if err := put(file, name, field, value); err != nil || field != api.URLField {
			return err
		}
		return (api.OpenAICompat{BaseURL: yamlfile.Get(file, field).Value}).CheckURL()
	})
}

func Reset(dir, name, field string) error {
	return edit(dir, name, false, func(file *yaml.Node) error {
		if _, err := fieldNamed(name, field); err != nil {
			return err
		}
		if field == api.URLField {
			return said.Errorf("%s needs a URL: set another (`%s`), or remove it (`%s`)", name, said.Cmd("settings", "set", settings.OfProvider(name, field), "<url>"), said.Cmd("providers", "remove", name))
		}
		yamlfile.Delete(file, field)
		return nil
	})
}

func put(file *yaml.Node, of, field, value string) error {
	def, err := fieldNamed(of, field)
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
