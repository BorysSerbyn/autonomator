package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"go.yaml.in/yaml/v3"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

const sectionKey = "settings"

type State struct {
	Setting
	Value       any    `json:"value"`
	IsDefault   bool   `json:"isDefault"`
	ValueText   string "json:\"valueText\" desc:\"ValueText and DefaultText are the values written the way `settings set`\\ntakes them (\\\"\\\" when unset), for frontends to show and send back as is.\""
	DefaultText string `json:"defaultText"`
	Inactive    string `json:"inactive,omitempty" desc:"Inactive says why the setting has no effect now: it's for another\nllm.backend than the one in use."`
}

type Store struct {
	Path string
	Read func(path string) ([]byte, error)
}

func (s Store) Set(key, input string) error {
	def, ok := Lookup(key)
	if !ok {
		return unknownKey(key)
	}
	v, err := def.Parse(input)
	if err != nil {
		return err
	}
	return s.edit(func(section *yaml.Node) error {
		var val yaml.Node
		if err := val.Encode(v); err != nil {
			return err
		}
		yamlfile.Set(section, key, &val)
		return nil
	})
}

func (s Store) Reset(key string) error {
	if _, ok := Lookup(key); !ok {
		return unknownKey(key)
	}
	return s.edit(func(section *yaml.Node) error {
		yamlfile.Delete(section, key)
		return nil
	})
}

func unknownKey(key string) error {
	return fmt.Errorf("unknown setting %q (see `"+product.Command+" settings list`)", key)
}

func (s Store) Saved() (map[string]any, error) {
	read := s.Read
	if read == nil {
		read = os.ReadFile
	}
	raw, err := read(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Settings map[string]any `yaml:"settings"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("config %s: %w", s.Path, err)
	}
	if file.Settings == nil {
		file.Settings = map[string]any{}
	}
	return file.Settings, nil
}

func (s Store) edit(fn func(section *yaml.Node) error) error {
	return yamlfile.EditSection(s.Path, sectionKey, fn)
}
