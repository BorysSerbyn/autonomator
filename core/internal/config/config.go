package config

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

	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/yamlfile"
)

type FormerSection struct{ Key, Now string }

var formerSections = []FormerSection{
	{Key: "mcpServers", Now: "plugins/<name>/plugin.yaml"},
	{Key: "accounts", Now: "plugins/<name>/plugin.yaml, with accountOf"},
	{Key: "remotes", Now: "remotes/<name>.yaml"},
}

const formerAPISettings = "llm.api."

func FormerSettings(saved map[string]any) (there []FormerSection) {
	for _, key := range slices.Sorted(maps.Keys(saved)) {
		if strings.HasPrefix(key, formerAPISettings) {
			there = append(there, FormerSection{Key: key, Now: "providers/<name>.yaml"})
		}
	}
	return there
}

func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, product.Folder, "config.yaml"), nil
}

func Former(path string, read func(path string) ([]byte, error)) ([]FormerSection, error) {
	raw, err := read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Settings yaml.Node            `yaml:"settings"`
		Others   map[string]yaml.Node `yaml:",inline"`
	}
	if err := yamlfile.DecodeStrict(raw, &file); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	var there []FormerSection
	for _, former := range formerSections {
		if _, is := file.Others[former.Key]; is {
			there = append(there, former)
			delete(file.Others, former.Key)
		}
	}
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(file.Others)) {
		errs = append(errs, fmt.Errorf("config %s: there's no section %q", path, key))
	}
	return there, errors.Join(errs...)
}
